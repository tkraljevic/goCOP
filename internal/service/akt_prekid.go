package service

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"gocop/internal/models"
	"gocop/internal/repository"
)

// naSnazi su ovjereni akti i, po ID-u akta o uspostavi, dionice na kojima
// njegov stadij još traje (models.TrajePoAktu)
type naSnazi struct {
	ovjereni []models.Akt
	traje    map[string][]string
}

// aktiNaSnazi čita ovjerene akte svih letvi: stadij na dionici može prekinuti
// i akt po drugoj letvi
func (s *AktService) aktiNaSnazi(ctx context.Context) (naSnazi, error) {
	ovjereni, err := s.repo.ListAkti(ctx, repository.FiltarAkata{Status: models.AktOvjeren})
	if err != nil {
		return naSnazi{}, err
	}
	return naSnazi{ovjereni: ovjereni, traje: models.TrajePoAktu(ovjereni)}, nil
}

// uspostave su akti o uspostavi stupnja (prazno = bilo kojeg) po vodomjeru
// (prazno = po bilo kojem) kojima stadij još traje na barem jednoj dionici,
// najnoviji prvo
func (n naSnazi) uspostave(stationID string, stupanj models.DefensePhase) []models.Akt {
	var out []models.Akt
	for _, u := range n.ovjereni {
		if (stationID == "" || u.StationID == stationID) && neponistenaUspostava(u, stupanj) && len(n.traje[u.ID]) > 0 {
			out = append(out, u)
		}
	}
	return out
}

// veziPrekid upisuje u nacrt prekida akte o uspostavi koje stavlja izvan
// snage: rečenicu sa svima, odabrani ili zadnji kao poveznicu i njegov
// razlog (led). Bez takvog akta prekid ostaje bez rečenice. Kad označene
// dionice imaju važeće akte i obrane od poplava i obrane od leda, nacrt se
// ne sastavlja.
func (s *AktService) veziPrekid(ctx context.Context, a *models.Akt, odabrani string) error {
	n, err := s.aktiNaSnazi(ctx)
	if err != nil {
		return err
	}
	akti := n.uPrekidu(a)
	i, err := izaberiAktPrekida(n, a, akti, odabrani)
	if err != nil {
		return err
	}
	if len(akti) > 0 {
		a.PrekidaAktID, a.IzvanSnage, a.Led = akti[i].ID, models.RecenicaIzvanSnage(akti...), akti[i].Led
	}
	return nil
}

// izaberiAktPrekida provjerava odabrani akt i da označene dionice ne miješaju
// obranu od poplava i obranu od leda, pa vraća indeks akta na koji se prekid veže.
func izaberiAktPrekida(n naSnazi, a *models.Akt, akti []models.AktUPrekidu, odabrani string) (int, error) {
	i := 0
	if odabrani != "" {
		i = slices.IndexFunc(akti, func(u models.AktUPrekidu) bool { return u.ID == odabrani })
	}
	if i < 0 {
		return -1, fmt.Errorf("odabrani akt nije ovjereni, neponišteni akt o uspostavi istog stadija u %s %d koji na označenim dionicama još traje",
			models.Terms().Get("bp"), a.AreaID)
	}
	if err := provjeriJednuVrstuPrekida(n, a, akti); err != nil {
		return -1, err
	}
	return i, nil
}

// provjeriJednuVrstuPrekida odbija nacrt prekida kad označene dionice imaju
// važeće akte i obrane od poplava i obrane od leda.
func provjeriJednuVrstuPrekida(n naSnazi, a *models.Akt, akti []models.AktUPrekidu) error {
	poplava, led := dionicePoVrstiPrekida(n, a.Sifre(), akti)
	if len(poplava) == 0 || len(led) == 0 {
		return nil
	}
	return fmt.Errorf("za obranu od poplava i obranu od leda treba zaseban prekid — za obranu od poplava: %s; za obranu od leda: %s",
		opisDionicaPrekida(poplava), opisDionicaPrekida(led))
}

func dionicePoVrstiPrekida(n naSnazi, oznacene []string, akti []models.AktUPrekidu) (poplava, led []string) {
	for _, u := range akti {
		cilj := &poplava
		if u.Led {
			cilj = &led
		}
		dodajOznacene(cilj, n.traje[u.ID], oznacene)
	}
	slices.Sort(poplava)
	slices.Sort(led)
	return poplava, led
}

func dodajOznacene(cilj *[]string, traje, oznacene []string) {
	for _, kod := range traje {
		if slices.Contains(oznacene, kod) && !slices.Contains(*cilj, kod) {
			*cilj = append(*cilj, kod)
		}
	}
}

func opisDionicaPrekida(dionice []string) string {
	if len(dionice) == 1 {
		return "dionica " + dionice[0]
	}
	return "dionice " + strings.Join(dionice[:len(dionice)-1], ", ") + " i " + dionice[len(dionice)-1]
}

// uPrekidu su akti o uspostavi koje prekid stavlja izvan snage: istog stupnja
// i u istom branjenom području, a stadij koji su proglasili još traje na barem
// jednoj dionici prekida. Vodomjer akta nije važan: dionica ih može imati
// više, a prekid po jednom ukida i obranu proglašenu po drugom. Letva
// mjerodavna za dva područja ima akt za svako, a prekid jednoga ne smije
// staviti izvan snage akt drugoga.
func (n naSnazi) uPrekidu(a *models.Akt) []models.AktUPrekidu {
	var out []models.AktUPrekidu
	for _, u := range n.uspostave("", a.Stupanj) {
		if p, ima := models.UPrekidu(u, n.traje[u.ID], *a); ima && u.AreaID == a.AreaID {
			out = append(out, p)
		}
	}
	return out
}

// prekidaIsteAkte: nacrt prekida ovjerava se samo dok navodi iste akte o
// uspostavi koje bi naveo da se sastavlja sada. Drugi prekid, poništenje ili
// uspostava ovjereni poslije sastavljanja nacrta mijenjaju popis, pa bi
// potpisan akt naveo krive akte.
func (s *AktService) prekidaIsteAkte(ctx context.Context, a *models.Akt) error {
	if a.Radnja != models.AktPrekid {
		return nil
	}
	n, err := s.aktiNaSnazi(ctx)
	if err != nil {
		return err
	}
	izostavljeni, suvisni := models.PromjenaPrekida(*a, n.uPrekidu(a), n.ovjereni)
	var promjena []string
	if len(izostavljeni) > 0 {
		promjena = append(promjena, "nije naveden "+models.OznakeAkata(izostavljeni))
	}
	if len(suvisni) > 0 {
		promjena = append(promjena, models.OznakeAkata(suvisni)+" na ovim dionicama više ne traje")
	}
	if len(promjena) == 0 {
		return nil
	}
	savjet := ""
	if slices.ContainsFunc(suvisni, func(u models.Akt) bool { return len(n.traje[u.ID]) > 0 }) {
		savjet = ". Ako akt spominješ jer drugdje ostaje na snazi, to napiši u napomeni, a ne u ovoj rečenici"
	}
	return fmt.Errorf("akt se ne može ovjeriti — popis akata koje prekida više nije isti kao u nacrtu: %s; pripremi novi prekid%s", strings.Join(promjena, ", a "), savjet)
}

// najviseZaPrekid: koliko se akata o uspostavi nudi za prekid
const najviseZaPrekid = 20

// AktiZaPrekid su ovjereni, neponišteni akti o uspostavi po vodomjeru kojima
// stadij još traje na barem jednoj dionici, najnoviji prvo; stupanj prazno =
// svi stupnjevi
func (s *AktService) AktiZaPrekid(ctx context.Context, stationID string, stupanj models.DefensePhase) ([]models.Akt, error) {
	n, err := s.aktiNaSnazi(ctx)
	if err != nil {
		return nil, err
	}
	out := n.uspostave(stationID, stupanj)
	return out[:min(len(out), najviseZaPrekid)], nil
}

// DioniceZaPrekid su dionice akta o uspostavi na kojima njegov stadij još
// traje; njih obrazac otvoren s „Prekini” označi. Kad ih nema, greška kaže
// zašto: akt je već prekinut i kojim aktom, poništen je ili nije ovjeren.
func (s *AktService) DioniceZaPrekid(ctx context.Context, aktID string) ([]string, error) {
	n, err := s.aktiNaSnazi(ctx)
	if err != nil {
		return nil, fmt.Errorf("ovjereni akti nisu pročitani (%w)", err)
	}
	if dionice := n.traje[aktID]; len(dionice) > 0 {
		return dionice, nil
	}
	return nil, n.zastoNeTraje(aktID)
}

// zastoNeTraje kaže zašto stadij koji je proglasio akt više ne traje ni na
// jednoj dionici
func (n naSnazi) zastoNeTraje(aktID string) error {
	i := slices.IndexFunc(n.ovjereni, func(a models.Akt) bool { return a.ID == aktID })
	if i < 0 {
		return errors.New("odabrani akt nije među ovjerenim aktima")
	}
	a := n.ovjereni[i]
	if a.Storniran() {
		return fmt.Errorf("akt %s je poništen", a.Oznaka())
	}
	prekidi := models.PrekidiAkta(n.ovjereni, a)
	switch len(prekidi) {
	case 0:
		return fmt.Errorf("akt %s nije proglasio stadij koji se može prekinuti", a.Oznaka())
	case 1:
		return fmt.Errorf("akt %s već je prekinut aktom %s", a.Oznaka(), models.OznakeAkata(prekidi))
	}
	return fmt.Errorf("akt %s već je prekinut aktima %s", a.Oznaka(), models.OznakeAkata(prekidi))
}
