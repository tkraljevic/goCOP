package javnivodostaji

// Rezerva za mađarske letve: kad vizugy.hu kasni ili ne odgovara, sati koji
// letvi nedostaju uzimaju se s DanubeHIS-a.

import (
	"cmp"
	"context"
	"slices"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
)

const (
	// rokRezerveKruga je koliko rezerva smije trajati u jednom krugu, za sve
	// letve zajedno. DanubeHIS koji odgovara, ali sporo, ne broji se kao
	// izvor koji šuti, pa bi krug bez ovoga trajao i osam minuta.
	rokRezerveKruga = 2 * time.Minute
	// rokProtoka je koliko rezerva čeka stranicu protoka jedne letve. Protok
	// je dodatak uz vodostaj, pa se na njega čeka kratko i samo jednom.
	rokProtoka = 5 * time.Second
	// rezervaVrijedi je koliko vodostaj s DanubeHIS-a smije biti star da se
	// zbog njega vizugy.hu ni ne pita. DanubeHIS je sat-dva iza mjerenja.
	rezervaVrijedi = 3 * time.Hour
)

// rezervaKruga je što se u ovom krugu već zna o vizugy.hu i njegovoj rezervi
type rezervaKruga struct {
	trajala      time.Duration      // koliko je rezerva već čekala
	protokIsteka int                // koliko je puta stranica protoka premašila rokProtoka
	vizugyIsteka int                // na koliko je letvi vizugy.hu istekao, i kad je ponovljeni upit uspio
	procitano    map[string][]Redak // vodostaji DanubeHIS-a po oznaci; prazno kad ih nije dao
}

// uRoku radi posao rezerve do kraja roka kruga i pribraja koliko je trajao.
// Istek tog roka nije krivnja izvora, pa mu ga ocitanjaIzvora ne broji.
func (k *rezervaKruga) uRoku(ctx context.Context, posao func(context.Context)) {
	pocetak := time.Now()
	defer func() { k.trajala += time.Since(pocetak) }()
	ctx, otkazi := context.WithTimeout(ctx, rokRezerveKruga-k.trajala)
	defer otkazi()
	posao(ctx)
}

// redomRezerve slaže letve koje imaju rezervu tako da prva ide ona s
// najstarijim vodostajem, a letva bez vodostaja prije svih. Kad je DanubeHIS
// spor, rokRezerveKruga ne stigne za sve, pa bi po nazivu uvijek iste ostale
// bez vodostaja. Ostale letve ostaju na svojim mjestima.
func (u *Uvoznik) redomRezerve(ctx context.Context, letve []models.Station) []models.Station {
	var mjesta []int
	var sRezervom []models.Station
	zadnji := map[uuid.UUID]int64{}
	sada := time.Now()
	for i, st := range letve {
		if RezervaDanubeHIS[st.Code] == "" {
			continue
		}
		mjesta, sRezervom = append(mjesta, i), append(sRezervom, st)
		// Razine uz razdoblje daju i zadnji vodostaj prije njega
		razine, err := u.Spremiste.Razine(ctx, st.ID.String(), sada, sada)
		if err != nil {
			u.Zapisnik("javni vodostaji: %s: zadnji vodostaj se ne da pročitati: %v", st.Name, err)
		}
		for kad := range razine {
			zadnji[st.ID] = max(zadnji[st.ID], kad)
		}
	}
	slices.SortStableFunc(sRezervom, func(a, b models.Station) int { return cmp.Compare(zadnji[a.ID], zadnji[b.ID]) })
	out := slices.Clone(letve)
	for i, mjesto := range mjesta {
		out[mjesto] = sRezervom[i]
	}
	return out
}

// dohvatiVizugy čita mađarsku letvu s vizugy.hu i dopuni je rezervom. Kad
// vizugy.hu u krugu istekne na SporIzvorNakon letvi, makar između njih i
// odgovorio, prvo ide DanubeHIS, a vizugy.hu samo ako on nema svjež
// vodostaj. Izvor koji odgovori svaki drugi ili treći put nikad ne istekne
// dvaput zaredom, pa bi krug inače čekao minutu na svakoj drugoj letvi.
func (u *Uvoznik) dohvatiVizugy(ctx context.Context, st *models.Station, izvor Izvor, adresa string, krug *rezervaKruga) (dohvaceno, error) {
	if krug.vizugyIsteka >= SporIzvorNakon && svjezaRezerva(u.satiRezerve(ctx, st, krug)) {
		return u.dopuniRezervom(ctx, st, dohvaceno{}, errSporIzvor, krug)
	}
	redci, ponovljen, err := u.ocitanjaIzvora(ctx, rokIzvora, izvor, adresa)
	if ponovljen {
		krug.vizugyIsteka++
	}
	return u.dopuniRezervom(ctx, st, dohvaceno{redci: redci}, err, krug)
}

// svjezaRezerva javlja ima li DanubeHIS vodostaj zbog kojeg vizugy.hu ne
// treba pitati. Redci su složeni od najstarijeg.
func svjezaRezerva(redci []Redak) bool {
	return len(redci) > 0 && time.Since(redci[len(redci)-1].Kad) <= rezervaVrijedi
}

// rezervaDanubeHIS vraća sate s DanubeHIS-a kasnije od zadnjeg očitanja s
// vizugy.hu, kad je ono starije od RezervaNakon (ili ga nema). Letva bez
// oznake na DanubeHIS-u ne dobiva ništa.
func (u *Uvoznik) rezervaDanubeHIS(ctx context.Context, st *models.Station, zadnje time.Time, krug *rezervaKruga) []Redak {
	if !zadnje.IsZero() && time.Since(zadnje) <= RezervaNakon {
		return nil
	}
	var out []Redak
	for _, r := range u.satiRezerve(ctx, st, krug) {
		if r.Kad.After(zadnje) {
			out = append(out, r)
		}
	}
	if len(out) > 0 {
		krug.uRoku(ctx, func(ctx context.Context) { u.protokRezerve(ctx, RezervaDanubeHIS[st.Code], out, krug) })
	}
	return out
}

// satiRezerve su vodostaji letve s DanubeHIS-a, najstariji prvi; ništa kad ih
// nije dao ili kad je rezerva potrošila rokRezerveKruga. DanubeHIS se za
// jednu letvu pita jednom u krugu, i kad ne odgovori.
func (u *Uvoznik) satiRezerve(ctx context.Context, st *models.Station, krug *rezervaKruga) []Redak {
	oznaka, ima := RezervaDanubeHIS[st.Code]
	if !ima {
		return nil
	}
	if redci, bilo := krug.procitano[oznaka]; bilo {
		return redci
	}
	var redci []Redak
	krug.uRoku(ctx, func(ctx context.Context) {
		if ctx.Err() != nil {
			u.Zapisnik("javni vodostaji: %s: rezerva DanubeHIS: vrijeme za rezervu u ovom krugu je potrošeno, letva je preskočena", st.Name)
			return
		}
		var err error
		redci, _, err = u.ocitanjaIzvora(ctx, rokRezerve, DanubeHIS{Client: u.Client, BezProtoka: true}, AdresaDanubeHIS(oznaka))
		if err != nil {
			u.Zapisnik("javni vodostaji: %s: rezerva DanubeHIS: %v", st.Name, err)
		}
	})
	if krug.procitano == nil {
		krug.procitano = map[string][]Redak{}
	}
	krug.procitano[oznaka] = redci
	return redci
}

// protokRezerve dodaje protok uz sate rezerve. Kad stranica protoka u krugu
// SporIzvorNakon puta ne odgovori u roku, do kraja kruga se više ne čita.
func (u *Uvoznik) protokRezerve(ctx context.Context, oznaka string, redci []Redak, krug *rezervaKruga) {
	if krug.protokIsteka >= SporIzvorNakon {
		return
	}
	rok, otkazi := context.WithTimeout(ctx, rokProtoka)
	defer otkazi()
	uzOznakuIzvora(rok, PodrijetloDanubeHIS, func(c context.Context) {
		err := DanubeHIS{Client: u.Client}.dodajProtok(c, oznaka, redci)
		if err == nil || !isteklo(err) || ctx.Err() != nil {
			return
		}
		if krug.protokIsteka++; krug.protokIsteka == SporIzvorNakon {
			u.Zapisnik("javni vodostaji: stranica protoka na DanubeHIS-u ne odgovara; u ovom krugu se više ne čita")
		}
	})
}
