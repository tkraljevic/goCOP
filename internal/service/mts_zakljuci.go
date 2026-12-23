package service

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"gocop/internal/models"
	"gocop/internal/repository"
)

// ZakljuciPopis proknjižava razliku između police i knjige. Za svaku stavku
// koja odstupa piše se usklađenje, pa stanje poslije popisa pokazuje ono
// što je prebrojano — a povijest ostaje čitljiva: vidi se koliko je i kada
// nedostajalo.
func (s *MtsService) ZakljuciPopis(ctx context.Context, u *models.User, perms *models.UserPermissions, id string) error {
	p, err := s.repo.GetPopis(ctx, id)
	if err != nil {
		return err
	}
	if p == nil {
		return errors.New("Inventura nije pronađena.")
	}
	sk, err := s.repo.GetSkladiste(ctx, p.SkladisteID)
	if err != nil {
		return err
	}
	if u == nil || sk == nil || !s.SmijePisati(perms, sk) {
		return errors.New("Inventuru zaključuje skladištar ili uprava branjenog područja i sektora.")
	}
	// nacrt, katalog i knjižno stanje čitaju se iznova u trenutku zaključenja:
	// između sastavljanja i zaključenja mogao je netko upisati promet ili
	// promijeniti katalog
	return s.repo.ZakljuciPopis(ctx, id, func(z *repository.Zakljucenje) ([]models.Promet, error) {
		return zakljuciNacrt(z, sk, u, time.Now().In(models.Zagreb))
	})
}

// zakljuciNacrt zaključuje pročitani nacrt: stavkama upisuje knjižno stanje i
// vraća usklađenja kojima knjiga postaje jednaka prebrojanom
func zakljuciNacrt(z *repository.Zakljucenje, sk *models.Skladiste, u *models.User, sad time.Time) ([]models.Promet, error) {
	p, naDan := z.Popis, slozi(z.Vrste, z.NaDan)
	prazna := nistaPrebrojano(p) // prije redaka koje slaganje doda s količinom iz knjige
	if prazna {
		if err := (praznaInventura{dan: p.Dan, danas: sad, naDan: naDan, sada: slozi(z.Vrste, z.Sada)}).provjeri(); err != nil {
			return nil, err
		}
	}
	knjizno := knjiznoPoOblicima(naDan)
	p.Stavke = stavkeNacrta(p.Stavke, poOznaci(z.Vrste), knjizno)
	if prazna {
		p.Stavke = samoNule(p.Stavke, naDan)
	}
	var redci []models.Promet
	for i := range p.Stavke {
		st := &p.Stavke[i]
		st.Knjizno = knjizno[st.VrstaID+"|"+st.Oblik]
		razlika := st.Utvrdjeno - st.Knjizno
		if razlika == 0 {
			continue
		}
		redci = append(redci, models.Promet{Datum: p.Dan, VrstaID: st.VrstaID, Oblik: st.Oblik, Kolicina: razlika,
			Vrsta: models.PrometPopis, Sektor: sk.Sektor, SkladisteID: p.SkladisteID, PopisID: p.ID, UserID: u.ID.String(), UserName: u.FullName,
			Napomena: "usklađenje po inventuri na dan " + p.Dan.Format("2.1.2006.")})
	}
	p.ZakljucenoAt = &sad
	return redci, nil
}

// nistaPrebrojano javlja da u inventuri nijedna prebrojana količina nije veća
// od nule
func nistaPrebrojano(p *models.Popis) bool {
	return !slices.ContainsFunc(p.Stavke, func(st models.PopisnaStavka) bool { return st.Utvrdjeno > 0 })
}

// praznaInventura je inventura u kojoj ništa nije prebrojano, uz knjižno
// stanje njezina skladišta na dan inventure i sada
type praznaInventura struct {
	dan, danas  time.Time
	naDan, sada []models.StanjeVrste
}

// provjeri odbija zaključiti praznu inventuru, jer bi izbrisala robu koju
// knjiga pokazuje. Prolazi samo kad na dan inventure ni sada nijednog oblika
// nijedne vrste nema više od nule, a na dan inventure nekog ima manje od nule:
// tada nule ispravljaju knjigu. Zbroj po vrsti nije dovoljan. Uz prazno -30 i
// napunjeno 30 on je nula, a 30 napunjenih može doista stajati u skladištu.
func (p praznaInventura) provjeri() error {
	tada, sada := viseOdNule(p.naDan), viseOdNule(p.sada)
	minus := imaManjeOdNule(p.naDan)
	switch {
	case len(tada) == 0 && !minus: // toga dana nema što ispraviti
		return errors.New("Prazna inventura se ne zaključuje: upiši prebrojano stanje.")
	case len(tada) == 0 && len(sada) == 0:
		return nil
	case p.otpisPrazniSkladiste():
		return errors.New("Prazna inventura se ne zaključuje jer po knjizi u skladištu još ima: " + prvihNekoliko(tada) +
			". Upiši koliko je prebrojano. Ako u skladištu stvarno nema ničega, " + p.kakoOtpisati(minus))
	}
	ima := "po knjizi toga dana u skladištu ima: " + prvihNekoliko(tada)
	if len(tada) == 0 {
		ima = "po knjizi danas u skladištu ima: " + prvihNekoliko(sada)
	}
	return fmt.Errorf("Prazna inventura na dan %s se ne zaključuje jer %s. Stanje se od toga dana promijenilo: upiši koliko je tada prebrojano ili napravi inventuru na današnji dan.",
		p.dan.Format("2. 1. 2006."), ima)
}

// kakoOtpisati kaže što napraviti kad je skladište stvarno prazno, a po knjizi
// robe još ima. Poslije otpisa inventuru treba zaključiti samo dok je negdje
// ostalo manje od nule.
func (p praznaInventura) kakoOtpisati(minus bool) string {
	if !minus {
		return "otpiši što po knjizi još ima. Kad je stanje nula, inventuru ne treba zaključiti."
	}
	sDanom := ""
	if !pocetakDana(p.dan).Equal(pocetakDana(p.danas)) {
		sDanom = " s datumom " + p.dan.Format("2. 1. 2006.")
	}
	return "prvo otpiši što po knjizi još ima" + sDanom + ", pa inventuru zaključi ponovno."
}

// otpisPrazniSkladiste javlja da se sve čega na dan inventure ima više od
// nule može otpisati, i da poslije toga ni sada ničega nema više od nule.
// Nije tako kad je poslije dana inventure roba stigla ili otišla.
func (p praznaInventura) otpisPrazniSkladiste() bool {
	naDan := knjiznoPoOblicima(p.naDan)
	for kljuc, k := range knjiznoPoOblicima(p.sada) {
		otpis := max(naDan[kljuc], 0)
		if k > otpis+1e-9 || (otpis > 1e-9 && k < otpis-1e-9) {
			return false
		}
	}
	return true
}

// samoNule upisuje nulu u sve stavke prazne inventure i dodaje stavke za ono
// čega po knjizi ima manje od nule, a u nacrtu ga nema jer je nacrt stariji.
// Bez njih bi se inventura zaključila, a minus bi ostao.
func samoNule(stavke []models.PopisnaStavka, naDan []models.StanjeVrste) []models.PopisnaStavka {
	ima := map[string]bool{}
	for i := range stavke {
		stavke[i].Utvrdjeno = 0
		ima[stavke[i].VrstaID+"|"+stavke[i].Oblik] = true
	}
	for _, sv := range naDan {
		for _, o := range slices.Sorted(maps.Keys(sv.PoOblicima)) {
			if sv.PoOblicima[o] < -1e-9 && !ima[sv.Vrsta.ID+"|"+o] {
				stavke = append(stavke, models.PopisnaStavka{VrstaID: sv.Vrsta.ID, Oblik: o})
			}
		}
	}
	return stavke
}

// viseOdNule nabraja čega po knjizi ima više od nule, redom kataloga
func viseOdNule(stanje []models.StanjeVrste) []string {
	var out []string
	for _, sv := range stanje {
		for _, o := range slices.Sorted(maps.Keys(sv.PoOblicima)) {
			k := sv.PoOblicima[o]
			if k <= 1e-9 {
				continue
			}
			ime := sv.Vrsta.Naziv
			if o != models.OblikOsnovni {
				ime += " (" + models.OblikNaziv(o) + ")"
			}
			out = append(out, ime+" "+kolicinaTekst(k)+" "+sv.Vrsta.Jedinica)
		}
	}
	return out
}

// imaManjeOdNule javlja da nekog oblika neke vrste po knjizi ima manje od nule
func imaManjeOdNule(stanje []models.StanjeVrste) bool {
	return slices.ContainsFunc(stanje, func(sv models.StanjeVrste) bool {
		for _, k := range sv.PoOblicima {
			if k < -1e-9 {
				return true
			}
		}
		return false
	})
}

// prvihNekoliko spaja prva tri dijela popisa, da poruka o punom skladištu
// ostane kratka
func prvihNekoliko(popis []string) string {
	const najvise = 3
	if len(popis) <= najvise {
		return strings.Join(popis, ", ")
	}
	return strings.Join(popis[:najvise], ", ") + " i drugo"
}

// knjiznoPoOblicima je knjižno stanje po vrsti i obliku (ključ "vrsta|oblik")
func knjiznoPoOblicima(stanje []models.StanjeVrste) map[string]float64 {
	knjizno := map[string]float64{}
	for _, sv := range stanje {
		for o, k := range sv.PoOblicima {
			knjizno[sv.Vrsta.ID+"|"+o] = k
		}
	}
	return knjizno
}
