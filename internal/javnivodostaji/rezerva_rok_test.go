package javnivodostaji

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
)

// Izvor koji šuti ne smije potrošiti rok rezerve ni upisa. Testovi idu na
// probnom satu (synctest), pa dvije minute čekanja prođu odmah, a trajanje
// kruga se mjeri točno. Letve i brojke su izmišljene.

// mreza glumi poslužitelje izvora: oni iz suti ne odgovaraju dok upit ne
// istekne, ostali svojom stranicom odgovore za sekundu. Upit s već isteklim
// rokom padne prije slanja, kao i prava veza.
type mreza struct {
	suti     map[string]time.Duration // poslužitelj → rok njegova klijenta
	stranica http.HandlerFunc
	mu       sync.Mutex
	upita    map[string]int
}

func (m *mreza) RoundTrip(r *http.Request) (*http.Response, error) {
	if err := r.Context().Err(); err != nil {
		return nil, err
	}
	m.mu.Lock()
	m.upita[r.URL.Host]++
	m.mu.Unlock()
	rok, suti := m.suti[r.URL.Host]
	if !suti {
		rok = time.Second
	}
	cekaj := time.NewTimer(rok)
	defer cekaj.Stop()
	select {
	case <-r.Context().Done():
		return nil, r.Context().Err()
	case <-cekaj.C:
	}
	if suti {
		return nil, context.DeadlineExceeded
	}
	rec := httptest.NewRecorder()
	m.stranica(rec, r)
	return rec.Result(), nil
}

const (
	hostVizugy    = "www.vizugy.hu"
	hostDanubeHIS = "www.danubehis.org"
)

// spremisteSRokom odbija rad s isteklim rokom, kao i prava baza, i svaku
// letvu drži zasebno praznom
type spremisteSRokom struct{ *probnoSpremiste }

func (s spremisteSRokom) ZabiljeziPreuzimanje(ctx context.Context, id string, p models.Preuzimanje) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return s.probnoSpremiste.ZabiljeziPreuzimanje(ctx, id, p)
}

func (s spremisteSRokom) Vodostaji(ctx context.Context, id string, od, do time.Time) ([]models.UpisanoOcitanje, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return s.probnoSpremiste.Vodostaji(ctx, id, od, do)
}

// Postojeca: letva još nema nijedno očitanje
func (s spremisteSRokom) Postojeca(ctx context.Context, _ string, _, _ time.Time) (map[int64]bool, error) {
	return map[int64]bool{}, ctx.Err()
}

// Razine: ni vodostaja od kojeg bi se mjerio skok
func (s spremisteSRokom) Razine(ctx context.Context, _ string, _, _ time.Time) (map[int64]int, error) {
	return map[int64]int{}, ctx.Err()
}

func (s spremisteSRokom) Upisi(ctx context.Context, o []models.Reading) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	return s.probnoSpremiste.Upisi(ctx, o)
}

// satiDanubeHIS je stranica postaje sa zadnja tri puna sata
func satiDanubeHIS(w http.ResponseWriter, _ *http.Request) {
	sat := time.Now().In(models.Zagreb).Truncate(time.Hour)
	for i := range 3 {
		fmt.Fprintf(w, `<td class="views-field views-field-time" >%s</td><td class="views-field views-field-value x" >%d</td>`+
			`<td class="views-field views-field-unit" >cm</td><td class="views-field views-field-description" >Current water level</td>`,
			sat.Add(-time.Duration(i)*time.Hour).Format("2006-01-02 15:04"), 100+i)
	}
}

// madarskeLetve su letve koje imaju rezervu na DanubeHIS-u
func madarskeLetve() []models.Station {
	var letve []models.Station
	for _, k := range []string{"budapest", "paks", "mohacs", "baja"} {
		letve = append(letve, models.Station{ID: uuid.New(), Name: k, Code: k, JavniUvoz: true,
			JavniURL: AdresaVizugy("16496059-97AB-11D4-BB62-00508BA24287")})
	}
	return letve
}

// uvoznikNaMrezi preuzima letve s probne mreže i skuplja dnevnik
func uvoznikNaMrezi(m *mreza, letve []models.Station) (*Uvoznik, *probnoSpremiste, *[]string) {
	m.upita = map[string]int{}
	sp := &probnoSpremiste{letve: letve}
	dnevnik := &[]string{}
	uv := NoviUvoznik(spremisteSRokom{sp}, func(f string, a ...any) { *dnevnik = append(*dnevnik, fmt.Sprintf(f, a...)) })
	uv.Client.HTTP = &http.Client{Transport: m}
	return uv, sp, dnevnik
}

// Kad vizugy.hu šuti, sati dolaze s DanubeHIS-a za svaku letvu, upišu se i
// preuzimanje se zabilježi, a krug čeka vizugy.hu samo na prve dvije.
func TestRezervaRadiKadVizugySuti(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := &mreza{suti: map[string]time.Duration{hostVizugy: 30 * time.Second}, stranica: satiDanubeHIS}
		letve := madarskeLetve()
		uv, sp, dnevnik := uvoznikNaMrezi(m, letve)
		pocetak := time.Now()
		if n := uv.PreuzmiSve(context.Background()); n != 3*len(letve) {
			t.Errorf("upisano %d, želim %d; dnevnik:\n%s", n, 3*len(letve), strings.Join(*dnevnik, "\n"))
		}
		// dvije letve po minutu i po dvije stranice DanubeHIS-a za svaku od četiri
		if d := time.Since(pocetak); d != 2*time.Minute+8*time.Second {
			t.Errorf("krug je trajao %s, želim 2 min 8 s", d)
		}
		for i := range letve {
			if s, _ := uv.Stanje(letve[i].ID.String()); s.Greska != "" || s.Novih != 3 {
				t.Errorf("%s: %+v", letve[i].Name, s)
			}
		}
		for _, o := range sp.upisano {
			if o.Origin != PodrijetloDanubeHIS {
				t.Errorf("podrijetlo %q", o.Origin)
			}
		}
		if len(sp.preuzimanja) != len(letve) {
			t.Errorf("zabilježeno %d preuzimanja, želim %d", len(sp.preuzimanja), len(letve))
		}
		if m.upita[hostVizugy] != 2*SporIzvorNakon {
			t.Errorf("vizugy.hu pitan %d puta, želim %d", m.upita[hostVizugy], 2*SporIzvorNakon)
		}
		if z := strings.Join(*dnevnik, "\n"); strings.Contains(z, PodrijetloDanubeHIS+" ne odgovara") {
			t.Errorf("šutnja vizugy.hu pripisana je DanubeHIS-u:\n%s", z)
		}
	})
}

// Kad šute oba izvora, krug na svaki čeka dvije letve, a ostale preskoči.
func TestKrugKadSuteObaIzvora(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := &mreza{suti: map[string]time.Duration{hostVizugy: 30 * time.Second, hostDanubeHIS: 20 * time.Second}}
		letve := madarskeLetve()
		uv, sp, _ := uvoznikNaMrezi(m, letve)
		pocetak := time.Now()
		uv.PreuzmiSve(context.Background())
		if d := time.Since(pocetak); d != 3*time.Minute+20*time.Second {
			t.Errorf("krug je trajao %s, želim 3 min 20 s", d)
		}
		if m.upita[hostVizugy] != 2*SporIzvorNakon || m.upita[hostDanubeHIS] != 2*SporIzvorNakon {
			t.Errorf("upita %v, želim po %d", m.upita, 2*SporIzvorNakon)
		}
		for i := range letve {
			s, _ := uv.Stanje(letve[i].ID.String())
			if s.Greska == "" || (s.Greska == errSporIzvor.Error()) != (i >= SporIzvorNakon) {
				t.Errorf("letva %d: %q", i+1, s.Greska)
			}
		}
		if len(sp.preuzimanja) != 0 {
			t.Errorf("zabilježeno %d preuzimanja, a nijedan izvor nije odgovorio", len(sp.preuzimanja))
		}
	})
}

// Krug koji istekne ili se prekine usred upita ne broji se izvoru: iduća
// letva ga opet pita.
func TestPrekidKrugaNeBrojiSeIzvoru(t *testing.T) {
	for ime, krug := range map[string]func() (context.Context, context.CancelFunc){
		"istekao": func() (context.Context, context.CancelFunc) {
			return context.WithTimeout(context.Background(), 10*time.Second)
		},
		"prekinut": func() (context.Context, context.CancelFunc) {
			ctx, otkazi := context.WithCancel(context.Background())
			time.AfterFunc(10*time.Second, otkazi)
			return ctx, otkazi
		},
	} {
		t.Run(ime, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				m := &mreza{suti: map[string]time.Duration{hostVizugy: 30 * time.Second}, stranica: satiDanubeHIS}
				letve := madarskeLetve()
				uv, _, _ := uvoznikNaMrezi(m, letve)
				for i := range 3 {
					ctx, otkazi := krug()
					uv.Preuzmi(ctx, &letve[i])
					otkazi()
				}
				if m.upita[hostVizugy] != 3 || m.upita[hostDanubeHIS] != 0 {
					t.Fatalf("upita %v, želim tri prema vizugy.hu", m.upita)
				}
				if uv.sporIzvor(PodrijetloVizugy) || uv.sporIzvor(PodrijetloDanubeHIS) {
					t.Errorf("prekid kruga pripisan je izvoru: %v", uv.spori)
				}
			})
		})
	}
}

// izvorDoRoka troši cijeli svoj rok, kao mletva.voda.hr kad joj svaki od
// nekoliko upita po letvi kasni
type izvorDoRoka struct{}

func (izvorDoRoka) Naziv() string          { return Podrijetlo }
func (izvorDoRoka) Prepoznaje(string) bool { return true }
func (izvorDoRoka) Ocitanja(ctx context.Context, _ string) ([]Redak, error) {
	<-ctx.Done()
	return nil, ctx.Err()
}

// I popis postaja, rezerva za stranicu Hrvatskih voda, ima svoj rok.
func TestPopisRadiKadStranicaPotrosiRok(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := &mreza{stranica: func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodPost {
				http.NotFound(w, r)
				return
			}
			fmt.Fprintf(w, `[{"PostajaID":424,"Naziv":"Primjerovo","ZadnjeOcitanjeVrijednost":111,"ZadnjeOcitanje":"%s h"}]`,
				time.Now().In(models.Zagreb).Truncate(time.Hour).Format("02.01.2006. 15:04"))
		}}
		st := models.Station{ID: uuid.New(), Name: "Primjerovo", Code: "primjerovo", JavniURL: AdresaPostaje(Postaja{ID: 424})}
		uv, sp, _ := uvoznikNaMrezi(m, nil)
		uv.Izvori = []Izvor{izvorDoRoka{}}
		s := uv.Preuzmi(context.Background(), &st)
		if s.Greska != "" || s.Novih != 1 || len(sp.preuzimanja) != 1 || *sp.upisano[0].LevelCm != 111 {
			t.Errorf("stanje %+v, preuzimanja %d", s, len(sp.preuzimanja))
		}
	})
}
