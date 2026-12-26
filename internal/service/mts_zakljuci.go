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
		if err := (praznaInventura{dan: p.Dan, danas: sad, naDan: naDan, sada: slozi(z.Vrste, z.Sada), upisana: z.Upisana}).provjeri(); err != nil {
			return nil, err
		}
	} else if izvan := vrsteIzvanNacrta(p.Stavke, naDan); len(izvan) > 0 {
		return nil, fmt.Errorf("U nacrtu nisu upisane vrste kojih po knjizi ima: %s. Klikni „Uredi”, prebroji dodane retke i spremi, pa inventuru zaključi ponovno.",
			strings.Join(kolicine(izvan, razlicitoOdNule), ", "))
	}
	knjizno, vrste := knjiznoStanja(z.NaDan), poOznaci(z.Vrste)
	if bez := bezRetka(p.Stavke, vrste, z.Upisana); len(bez) > 0 {
		return nil, fmt.Errorf("Ova je inventura već zaključena na drugom računalu, a u ovom nacrtu nema redaka koji su ondje prebrojani: %s. Klikni „Uredi”, prebroji ih i spremi, pa inventuru zaključi ponovno.",
			strings.Join(bez, ", "))
	}
	p.Stavke = stavkeNacrta(p.Stavke, vrste, knjizno)
	if prazna { // stanje se smjelo promijeniti: praznaInventura jamči da poslije nje ničega nema
		p.Stavke = samoNule(p.Stavke, naDan)
	} else if promjene := promjeneKnjiznog(p.Stavke, vrste, knjizno); len(promjene) > 0 {
		return nil, fmt.Errorf("Otkad je nacrt spremljen, promijenilo se knjižno stanje: %s. Klikni „Uredi”, prebroji te retke i spremi, pa inventuru zaključi ponovno.",
			strings.Join(promjene, "; "))
	}
	var redci []models.Promet
	for i := range p.Stavke {
		st := &p.Stavke[i]
		st.Knjizno = knjizno[st.VrstaID+"|"+st.Oblik]
		razlika := st.Utvrdjeno - st.Knjizno
		if !razlicitoOdNule(razlika) {
			continue
		}
		redci = append(redci, models.Promet{Datum: p.Dan, VrstaID: st.VrstaID, Oblik: st.Oblik, Kolicina: razlika,
			Vrsta: models.PrometPopis, Sektor: sk.Sektor, SkladisteID: p.SkladisteID, PopisID: p.ID, UserID: u.ID.String(), UserName: u.FullName,
			Napomena: "usklađenje po inventuri na dan " + p.Dan.Format("2.1.2006.")})
	}
	p.ZakljucenoAt = &sad
	return redci, nil
}

// bezRetka nabraja vrste i oblike za koje je inventura već upisala usklađenje, a
// u nacrtu ih nema: nacrt je stariji od zaključenja na drugom računalu. Novo
// zaključenje to bi usklađenje izbrisalo, iako taj redak nitko nije pogledao.
func bezRetka(stavke []models.PopisnaStavka, vrste map[string]models.VrstaSredstva, upisana []models.Promet) []string {
	ima := map[string]bool{}
	for _, st := range stavkePoOblicima(slices.Clone(stavke), vrste) {
		ima[st.VrstaID+"|"+st.Oblik] = true
	}
	var out []string
	for _, x := range upisana {
		v := vrste[x.VrstaID]
		if o := v.VodiKao(x.Oblik); !ima[x.VrstaID+"|"+o] {
			out = append(out, nazivRetka(v, o))
		}
	}
	return out
}

// promjeneKnjiznog nabraja retke nacrta kojima se knjižno stanje promijenilo
// otkad je nacrt spremljen: koliko je bilo i koliko je sada. Prebrojano je
// uspoređeno sa starim stanjem, pa bi se nova roba otpisala kao manjak, a
// izdana upisala kao višak.
func promjeneKnjiznog(stavke []models.PopisnaStavka, vrste map[string]models.VrstaSredstva, knjizno map[string]float64) []string {
	var out []string
	for _, st := range uzSadasnjeKnjizno(stavke, knjizno) {
		v, uKatalogu := vrste[st.VrstaID]
		if !uKatalogu {
			v.Naziv = "sredstvo obrisano iz kataloga (" + st.VrstaID + ")"
		}
		if st.KnjiznoPrije != nil {
			out = append(out, fmt.Sprintf("%s bilo %s, sada %s %s", nazivRetka(v, st.Oblik), kolicinaTekst(*st.KnjiznoPrije), kolicinaTekst(st.Knjizno), v.Jedinica))
		}
	}
	return out
}

// uzSadasnjeKnjizno vraća retke nacrta sa sadašnjim knjižnim stanjem (ključ
// "vrsta|oblik"). Redak kojem se ono promijenilo pamti i koliko je bilo.
// Prebrojano ostaje kako je upisano. Isto vrijedi za vrstu obrisanu iz
// kataloga: njezina roba i dalje stoji u knjizi.
func uzSadasnjeKnjizno(stavke []models.PopisnaStavka, knjizno map[string]float64) []models.PopisnaStavka {
	out := slices.Clone(stavke)
	for i := range out {
		st := &out[i]
		k, prije := knjizno[st.VrstaID+"|"+st.Oblik], st.Knjizno
		if razlicitoOdNule(k - prije) {
			st.Knjizno, st.KnjiznoPrije = k, &prije
		}
	}
	return out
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
	upisana     []models.Promet // usklađenja koja je ova inventura već upisala na drugom računalu
}

// provjeri odbija zaključiti praznu inventuru, jer bi izbrisala robu koju
// knjiga pokazuje ili upisala robu koje nema. Prolazi samo kad na dan inventure
// nijednog oblika nijedne vrste nema više od nule, a nekog ima manje, i kad
// poslije usklađenja ni danas ničega nema: tada nule ispravljaju knjigu. Zbroj
// po vrsti nije dovoljan. Uz prazno -30 i napunjeno 30 on je nula, a 30
// napunjenih može doista stajati u skladištu. Roba koju je ista inventura
// prebrojala na drugom računalu otpisuje se izričito, ne praznom inventurom.
func (p praznaInventura) provjeri() error {
	tada, minus := kolicine(p.naDan, viseOdNule), kolicine(p.naDan, manjeOdNule)
	poslije := kolicine(p.poslijeUskladjenja(), razlicitoOdNule)
	switch {
	case len(tada) == 0 && len(minus) == 0: // toga dana nema što ispraviti
		if manjak := kolicine(p.sada, manjeOdNule); len(manjak) > 0 {
			return fmt.Errorf("Prazna inventura na dan %s se ne zaključuje jer je manjak nastao poslije toga dana (%s). Napravi inventuru na današnji dan.",
				p.dan.Format("2. 1. 2006."), prvihNekoliko(manjak))
		}
		return p.vecPrebrojano()
	case len(poslije) > 0:
		return p.promijenjenoPoslije(tada, poslije)
	case len(tada) > 0:
		return errors.New("Prazna inventura se ne zaključuje jer po stanju u skladištu još ima: " + prvihNekoliko(tada) +
			". Upiši koliko je prebrojano. Ako u skladištu stvarno nema ničega, " + p.kakoOtpisati(len(minus) > 0))
	}
	return nil
}

// vecPrebrojano odlučuje o praznoj inventuri kojoj po knjizi nema što
// ispraviti. Kad je drugo računalo po istoj inventuri upisalo robu, nule bi je
// izbrisale, pa je prvo treba otpisati; kad je upisalo samo manjak, nule ga
// ispravljaju.
func (p praznaInventura) vecPrebrojano() error {
	vrste := map[string]models.VrstaSredstva{}
	for _, sv := range p.naDan {
		vrste[sv.Vrsta.ID] = sv.Vrsta
	}
	var ima []string
	for _, x := range p.upisana {
		if v := vrste[x.VrstaID]; viseOdNule(x.Kolicina) {
			ima = append(ima, nazivRetka(v, v.VodiKao(x.Oblik))+" "+kolicinaTekst(x.Kolicina)+" "+v.Jedinica)
		}
	}
	switch {
	case len(p.upisana) == 0:
		return errors.New("Prazna inventura se ne zaključuje: upiši prebrojano stanje.")
	case len(ima) > 0:
		return errors.New("Prazna inventura se ne zaključuje jer je na drugom računalu po njoj već prebrojano: " + prvihNekoliko(ima) +
			". Upiši koliko je prebrojano. Ako u skladištu stvarno nema ničega, " + p.kakoOtpisati(true))
	}
	return nil
}

// poslijeUskladjenja je stanje danas kakvo bi bilo kad bi inventura na svoj dan
// upisala nule: ostaje samo ono što se od toga dana promijenilo. Oblik kojeg
// danas nema u stanju mogao je toga dana biti u minusu, pa se gledaju oba dana.
func (p praznaInventura) poslijeUskladjenja() []models.StanjeVrste {
	naDan := map[string]map[string]float64{}
	for _, sv := range p.naDan {
		naDan[sv.Vrsta.ID] = sv.PoOblicima
	}
	out := make([]models.StanjeVrste, 0, len(p.sada))
	for _, sv := range p.sada {
		sv.PoOblicima = maps.Clone(sv.PoOblicima)
		for o, k := range naDan[sv.Vrsta.ID] {
			sv.PoOblicima[o] -= k
		}
		out = append(out, sv)
	}
	return out
}

// promijenjenoPoslije je poruka kad se stanje poslije dana inventure
// promijenilo, pa nule upisane na taj dan danas ne bi dale prazno skladište
func (p praznaInventura) promijenjenoPoslije(tada, poslije []string) error {
	sada := kolicine(p.sada, viseOdNule)
	ima, savjet := "bi po njoj danas u skladištu bilo: "+prvihNekoliko(poslije), "upiši koliko je tada prebrojano ili napravi inventuru na današnji dan."
	switch {
	case len(tada) > 0:
		ima = "po stanju toga dana u skladištu ima: " + prvihNekoliko(tada)
	case len(sada) > 0:
		ima = "po stanju danas u skladištu ima: " + prvihNekoliko(sada)
	case len(kolicine(p.sada, manjeOdNule)) == 0:
		savjet = "danas je stanje nula. Ako u skladištu stvarno nema ničega, inventuru ne treba zaključiti."
	}
	return fmt.Errorf("Prazna inventura na dan %s se ne zaključuje jer %s. Stanje se od toga dana promijenilo: %s", p.dan.Format("2. 1. 2006."), ima, savjet)
}

// kakoOtpisati kaže što napraviti kad je skladište stvarno prazno, a po stanju
// robe još ima. Poslije otpisa inventuru treba zaključiti samo dok je negdje
// ostalo manje od nule.
func (p praznaInventura) kakoOtpisati(minus bool) string {
	if !minus {
		return "otpiši što po stanju još ima. Kad je stanje nula, inventuru ne treba zaključiti."
	}
	sDanom := ""
	if !pocetakDana(p.dan).Equal(pocetakDana(p.danas)) {
		sDanom = " s datumom " + p.dan.Format("2. 1. 2006.")
	}
	return "prvo otpiši što po stanju još ima" + sDanom + ", pa inventuru zaključi ponovno."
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
			if manjeOdNule(sv.PoOblicima[o]) && !ima[sv.Vrsta.ID+"|"+o] {
				stavke = append(stavke, models.PopisnaStavka{VrstaID: sv.Vrsta.ID, Oblik: o})
			}
		}
	}
	return stavke
}

// uvjeti za kolicine: odstupanje do milijarditog dijela je nula
func viseOdNule(k float64) bool      { return k > 1e-9 }
func manjeOdNule(k float64) bool     { return k < -1e-9 }
func razlicitoOdNule(k float64) bool { return viseOdNule(k) || manjeOdNule(k) }

// kolicine nabraja vrste i oblike čija količina ispunjava uvjet, redom kataloga
func kolicine(stanje []models.StanjeVrste, uvjet func(k float64) bool) []string {
	var out []string
	for _, sv := range stanje {
		for _, o := range slices.Sorted(maps.Keys(sv.PoOblicima)) {
			k := sv.PoOblicima[o]
			if !uvjet(k) {
				continue
			}
			out = append(out, nazivRetka(sv.Vrsta, o)+" "+kolicinaTekst(k)+" "+sv.Vrsta.Jedinica)
		}
	}
	return out
}

// nazivRetka je ime retka inventure za poruku: vrsta i, kad ga ima, oblik
func nazivRetka(v models.VrstaSredstva, oblik string) string {
	if oblik == models.OblikOsnovni {
		return v.Naziv
	}
	return v.Naziv + " (" + models.OblikNaziv(oblik) + ")"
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

// knjiznoStanja je knjižno stanje po vrsti i obliku (ključ "vrsta|oblik"),
// izravno iz redaka stanja — pa uključuje i vrste obrisane iz kataloga.
func knjiznoStanja(stanja []models.Stanje) map[string]float64 {
	knjizno := map[string]float64{}
	for _, st := range stanja {
		knjizno[st.VrstaID+"|"+st.Oblik] += st.Kolicina
	}
	return knjizno
}
