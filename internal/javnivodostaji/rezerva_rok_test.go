package javnivodostaji

import (
	"context"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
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
	// traje, kad je zadano, kaže koliko traje odgovor na upit; od roka
	// klijenta (rokKlijenta) dalje upit istekne
	traje func(*http.Request) time.Duration
	mu    sync.Mutex
	upita map[string]int // po poslužitelju i po putanji
}

func (m *mreza) RoundTrip(r *http.Request) (*http.Response, error) {
	if err := r.Context().Err(); err != nil {
		return nil, err
	}
	m.mu.Lock()
	m.upita[r.URL.Host]++
	m.upita[r.URL.Path]++
	m.mu.Unlock()
	rok, suti := m.suti[r.URL.Host]
	if !suti {
		rok = time.Second
		if m.traje != nil {
			rok = m.traje(r)
			najvise := rokKlijenta(r.URL.Host)
			suti = rok >= najvise
			rok = min(rok, najvise)
		}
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

// rokKlijenta je koliko se čeka jedan odgovor: vizugyKlijent i zadaniKlijent
func rokKlijenta(host string) time.Duration {
	if host == hostVizugy {
		return 30 * time.Second
	}
	return 20 * time.Second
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

// zadnjeZabiljezeno je najnovije očitanje iz jedinog zabilježenog preuzimanja
func zadnjeZabiljezeno(t *testing.T, sp *probnoSpremiste) time.Time {
	t.Helper()
	if len(sp.preuzimanja) != 1 {
		t.Fatalf("zabilježeno %d preuzimanja, želim jedno", len(sp.preuzimanja))
	}
	return sp.preuzimanja[0].Zadnje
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

// Kad vizugy.hu šuti, a DanubeHIS odgovara, ali sporo, rezerva svih letvi
// zajedno traje najviše dvije minute, a stranica protoka koja dvaput ne
// odgovori za pet sekundi više se ne čita.
func TestRezervaNeOtezeKrug(t *testing.T) {
	for _, s := range []struct {
		ime               string
		vodostaj, protok  time.Duration
		krug              time.Duration
		opskrbljeno, puta int // letve koje dobiju sate i upiti stranici protoka
	}{
		{"stranica protoka šuti", time.Second, time.Hour, 2*time.Minute + 20*time.Second, 10, 2},
		{"stranica protoka spora", time.Second, 6 * time.Second, 2*time.Minute + 20*time.Second, 10, 2},
		{"sve stranice spore", 19 * time.Second, 19 * time.Second, 4 * time.Minute, 5, 2},
		{"sve radi", time.Second, time.Second, 2*time.Minute + 20*time.Second, 10, 10},
	} {
		t.Run(s.ime, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				protoka := 0
				m := &mreza{suti: map[string]time.Duration{hostVizugy: 30 * time.Second}, stranica: satiDanubeHIS,
					traje: func(r *http.Request) time.Duration {
						if r.URL.RawQuery != "" {
							protoka++
							return s.protok
						}
						return s.vodostaj
					}}
				letve := sveSRezervom()
				uv, _, dnevnik := uvoznikNaMrezi(m, letve)
				pocetak := time.Now()
				n := uv.PreuzmiSve(context.Background())
				if d := time.Since(pocetak); d != s.krug {
					t.Errorf("krug je trajao %s, želim %s", d, s.krug)
				}
				if n != 3*s.opskrbljeno || protoka != s.puta {
					t.Errorf("upisano %d, želim %d; stranica protoka čitana %d puta, želim %d", n, 3*s.opskrbljeno, protoka, s.puta)
				}
				z := strings.Join(*dnevnik, "\n")
				if preskoceno := strings.Count(z, "vrijeme za rezervu u ovom krugu je potrošeno"); preskoceno != max(0, len(letve)-s.opskrbljeno-1) {
					t.Errorf("preskočeno %d letvi:\n%s", preskoceno, z)
				}
				if uv.sporIzvor(PodrijetloDanubeHIS) {
					t.Error("DanubeHIS koji odgovara smatra se izvorom koji šuti")
				}
			})
		})
	}
}

// Kad vizugy.hu odgovori svaki drugi ili treći put, nikad ne istekne dvaput
// zaredom, pa ga krug ne preskoči. Poslije dvije letve na kojima je istekao
// prvo se pita DanubeHIS, a vizugy.hu samo ako on nema svjež vodostaj; ni tada
// se DanubeHIS za istu letvu ne pita dvaput.
func TestVizugyKojiOdgovaraPovremeno(t *testing.T) {
	for _, s := range []struct {
		ime               string
		svaki             int // vizugy.hu odgovori na svaki toliki upit
		kasni             int // koliko je sati star vodostaj na DanubeHIS-u
		krug              time.Duration
		vizugy, danubeHIS int // upiti: vizugy.hu, i vodostaji na DanubeHIS-u
		sVizugyja         int // letve s vodostajem s vizugy.hu
	}{
		// letva s vizugy.hu čeka 31 ili 61 s, a s DanubeHIS-a 2 s
		{"svaki drugi upit", 2, 1, 2*31*time.Second + 8*2*time.Second, 4, 8, 2},
		{"svaki treći upit", 3, 1, 2*time.Minute + time.Second + 9*2*time.Second, 5, 9, 1},
		{"svaki drugi upit, DanubeHIS stoji", 2, 30, 10*31*time.Second + 8*time.Second, 20, 8, 10},
	} {
		t.Run(s.ime, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				upit := 0
				m := &mreza{stranica: jedanSat(s.kasni), traje: func(r *http.Request) time.Duration {
					if r.URL.Host != hostVizugy {
						return time.Second
					}
					if upit++; upit%s.svaki == 0 {
						return time.Second
					}
					return time.Hour
				}}
				letve := sveSRezervom()
				uv, sp, dnevnik := uvoznikNaMrezi(m, letve)
				pocetak := time.Now()
				uv.PreuzmiSve(context.Background())
				if d := time.Since(pocetak); d != s.krug {
					t.Errorf("krug je trajao %s, želim %s", d, s.krug)
				}
				sLetve, sVizugyja := map[string]bool{}, 0
				for _, o := range sp.upisano {
					sLetve[o.StationID] = true
					if o.Origin == PodrijetloVizugy {
						sVizugyja++
					}
				}
				if len(sLetve) != len(letve) || sVizugyja != s.sVizugyja {
					t.Errorf("vodostaj ima %d letvi od %d, s vizugy.hu %d, želim %d", len(sLetve), len(letve), sVizugyja, s.sVizugyja)
				}
				danubeHIS := 0
				for _, oznaka := range RezervaDanubeHIS {
					danubeHIS += m.upita["/results/"+oznaka+"/h"]
				}
				if m.upita[hostVizugy] != s.vizugy || danubeHIS != s.danubeHIS {
					t.Errorf("upita prema vizugy.hu %d, želim %d; prema DanubeHIS-u %d, želim %d", m.upita[hostVizugy], s.vizugy, danubeHIS, s.danubeHIS)
				}
				if t.Failed() {
					t.Log(strings.Join(*dnevnik, "\n"))
				}
			})
		})
	}
}

// spremistePoLetvi pamti koja letva ima koji vodostaj, kao prava baza
type spremistePoLetvi struct {
	spremisteSRokom
	greska error // čitanja zadnjeg vodostaja prije kruga
}

func (s spremistePoLetvi) Razine(ctx context.Context, id string, od, do time.Time) (map[int64]int, error) {
	out := map[int64]int{}
	for _, o := range s.upisano {
		if o.StationID == id && !o.MeasuredAt.After(do) {
			out[o.MeasuredAt.Unix()] = *o.LevelCm
		}
	}
	if od.Equal(do) {
		return out, s.greska
	}
	return out, ctx.Err()
}

// Kad vizugy.hu šuti, a DanubeHIS je spor, rezerva u jednom krugu stigne samo
// za dio letvi. Prva ide letva s najstarijim vodostajem, pa nijedna ne ostane
// bez vodostaja dva kruga zaredom.
func TestRezervaNeOstavljaUvijekIsteLetve(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := &mreza{suti: map[string]time.Duration{hostVizugy: 30 * time.Second}, stranica: satiDanubeHIS,
			traje: func(*http.Request) time.Duration { return 18 * time.Second }}
		hv := letveHV(1)
		letve := slices.Insert(sveSRezervom(), 3, hv[0])
		uv, sp, _ := uvoznikNaMrezi(m, letve)
		uv.Spremiste = spremistePoLetvi{spremisteSRokom: spremisteSRokom{sp}}
		bezProslog := map[string]bool{}
		for krug := range 3 {
			pocetak, prije := time.Now(), len(sp.upisano)
			uv.PreuzmiSve(context.Background())
			bez := map[string]bool{}
			for _, st := range letve {
				if st.ID != hv[0].ID && !slices.ContainsFunc(sp.upisano[prije:], func(o models.Reading) bool { return o.StationID == st.ID.String() }) {
					bez[st.Name] = true
					if bezProslog[st.Name] {
						t.Errorf("krug %d: %s je bez vodostaja drugi put zaredom", krug+1, st.Name)
					}
				}
			}
			if len(bez) == 0 || len(bez) > len(letve)/2 {
				t.Errorf("krug %d: bez vodostaja %v, želim dio letvi, najviše pola", krug+1, bez)
			}
			bezProslog = bez
			time.Sleep(time.Until(pocetak.Add(time.Hour)))
		}
	})
}

// Slažu se samo letve s rezervom, i to na mjestima koja već drže. Kad se
// zadnji vodostaj ne da pročitati, dnevnik to kaže, a krug ide dalje.
func TestRedomRezerve(t *testing.T) {
	sada := time.Now()
	hv, m := letveHV(2), madarskeLetve()
	letve := []models.Station{m[0], hv[0], m[1], m[2], hv[1], m[3]}
	uv, sp, dnevnik := uvoznikNaMrezi(&mreza{}, nil)
	for i, prije := range []time.Duration{time.Hour, 5 * time.Hour, 0, 3 * time.Hour} { // m[2] nema vodostaj
		if prije > 0 {
			sp.upisano = append(sp.upisano, models.Reading{StationID: m[i].ID.String(), MeasuredAt: sada.Add(-prije), LevelCm: intPtr(50)})
		}
	}
	imena := func(letve []models.Station) string {
		var out []string
		for _, st := range letve {
			out = append(out, st.Name)
		}
		return strings.Join(out, ", ")
	}
	uv.Spremiste = spremistePoLetvi{spremisteSRokom: spremisteSRokom{sp}}
	const zeli = "mohacs, Primjerovo 1, paks, baja, Primjerovo 2, budapest"
	if got := imena(uv.redomRezerve(context.Background(), letve)); got != zeli {
		t.Errorf("redom %s, želim %s", got, zeli)
	}
	if imena(letve) != "budapest, Primjerovo 1, paks, mohacs, Primjerovo 2, baja" {
		t.Errorf("zadani popis je promijenjen: %s", imena(letve))
	}
	uv.Spremiste = spremistePoLetvi{spremisteSRokom: spremisteSRokom{sp}, greska: context.DeadlineExceeded}
	if got := uv.redomRezerve(context.Background(), letve); len(got) != len(letve) {
		t.Errorf("uz grešku čitanja ostalo %d letvi", len(got))
	}
	if z := strings.Join(*dnevnik, "\n"); !strings.Contains(z, "paks: zadnji vodostaj se ne da pročitati") {
		t.Errorf("dnevnik: %q", z)
	}
}

// jedanSat: stranica DanubeHIS-a nosi samo vodostaj star toliko sati koliko je
// zadano, a stranica vizugy.hu onaj zadnjeg punog sata
func jedanSat(kasni int) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		sat := time.Now().In(models.Zagreb).Truncate(time.Hour)
		if r.URL.Host == hostVizugy {
			fmt.Fprintf(w, "Vizallas = new Array(77);\nIdopont = new Array('%s');", sat.Format("2006.01.02. 15:04"))
			return
		}
		fmt.Fprintf(w, `<td class="views-field views-field-time" >%s</td><td class="views-field views-field-value x" >55</td>`+
			`<td class="views-field views-field-unit" >cm</td><td class="views-field views-field-description" >Current water level</td>`,
			sat.Add(-time.Duration(kasni)*time.Hour).Format("2006-01-02 15:04"))
	}
}

// sveSRezervom su sve letve koje imaju rezervu na DanubeHIS-u, po nazivu, kao
// iz baze
func sveSRezervom() []models.Station {
	var letve []models.Station
	for _, sifra := range slices.Sorted(maps.Keys(RezervaDanubeHIS)) {
		letve = append(letve, models.Station{ID: uuid.New(), Name: sifra, Code: sifra, JavniUvoz: true,
			JavniURL: AdresaVizugy("16496059-97AB-11D4-BB62-00508BA24287")})
	}
	return letve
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
		m := &mreza{stranica: samoPopis(0)}
		uv, sp, _ := uvoznikNaMrezi(m, nil)
		uv.Izvori = []Izvor{izvorDoRoka{}}
		s := uv.Preuzmi(context.Background(), &letveHV(1)[0])
		if s.Greska != "" || s.Novih != 1 || len(sp.preuzimanja) != 1 || *sp.upisano[0].LevelCm != 100 {
			t.Errorf("stanje %+v, preuzimanja %d", s, len(sp.preuzimanja))
		}
	})
}

const (
	hostHV      = "vodostaji.voda.hr"
	putPopisa   = "/Mapa/DohvatiPostajeZaMapu"
	putSektora  = "/Home/PregledVodostaja"
	putPostaje  = "/Home/PregledPodatakaPostaje"
	prvaPostaja = 901
)

// letveHV su letve Hrvatskih voda, postaje od prvaPostaja dalje
func letveHV(n int) []models.Station {
	var letve []models.Station
	for i := range n {
		ime := fmt.Sprintf("Primjerovo %d", i+1)
		letve = append(letve, models.Station{ID: uuid.New(), Name: ime, Code: fmt.Sprintf("primjerovo-%d", i+1), JavniUvoz: true,
			JavniURL: AdresaPostaje(Postaja{ID: prvaPostaja + i})})
	}
	return letve
}

// samoPopis: stranice postaja ne rade, a popis za tri postaje nosi vodostaj
// zadnjeg punog sata, star još toliko sati koliko je zadano. Vodostaj je 100
// uvećan za sat dana po UTC-u, da se vidi iz kojeg je čitanja.
func samoPopis(kasni int) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != putPopisa {
			http.Error(w, "x", http.StatusInternalServerError)
			return
		}
		sat := time.Now().Truncate(time.Hour)
		kad := sat.Add(-time.Duration(kasni) * time.Hour).In(models.Zagreb).Format("02.01.2006. 15:04")
		var redci []string
		for i := range 3 {
			redci = append(redci, fmt.Sprintf(`{"PostajaID":%d,"Naziv":"Primjerovo","ZadnjeOcitanjeVrijednost":%d,"ZadnjeOcitanje":"%s h"}`,
				prvaPostaja+i, 100+sat.UTC().Hour(), kad))
		}
		fmt.Fprintf(w, "[%s]", strings.Join(redci, ","))
	}
}

// Letva čija stranica ne radi dobije svaki sat novi vodostaj s popisa, a
// popis se čita jednom po krugu, bez stranica sektora.
func TestPopisSeCitaSvakiKrug(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := &mreza{stranica: samoPopis(0)}
		letve := letveHV(3)
		uv, sp, _ := uvoznikNaMrezi(m, letve)
		uv.Postaje(context.Background()) // obrazac letve svoj popis pamti dan
		m.upita = map[string]int{}
		for krug := range 5 {
			sp.upisano = nil
			if n := uv.PreuzmiSve(context.Background()); n != len(letve) {
				t.Fatalf("krug %d: upisano %d, želim %d", krug+1, n, len(letve))
			}
			sat := time.Now().Truncate(time.Hour)
			for _, o := range sp.upisano {
				if !o.MeasuredAt.Equal(sat) || *o.LevelCm != 100+sat.UTC().Hour() {
					t.Errorf("krug %d: %d cm u %s, želim vodostaj od %s", krug+1, *o.LevelCm, o.MeasuredAt, sat)
				}
			}
			time.Sleep(time.Hour)
		}
		if m.upita[putPopisa] != 5 || m.upita[putSektora] != 0 {
			t.Errorf("popis čitan %d puta u pet krugova, sektori %d", m.upita[putPopisa], m.upita[putSektora])
		}
		if len(sp.preuzimanja) != 5*len(letve) {
			t.Errorf("zabilježeno %d preuzimanja, želim %d", len(sp.preuzimanja), 5*len(letve))
		}
	})
}

// Popis oko :49 nosi već idući puni sat, pa se čita na početku kruga, a ne
// tek kad stranica postaje zakaže: prije nje krug zna minutama čekati druge
// izvore. Čita se i kad stranice rade, jednom, a bez letve Hrvatskih voda ne.
func TestPopisSeCitaNaPocetkuKruga(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := &mreza{suti: map[string]time.Duration{hostVizugy: 30 * time.Second, hostDanubeHIS: 20 * time.Second}}
		m.stranica = func(w http.ResponseWriter, r *http.Request) {
			kasni := 0
			if time.Now().Minute() >= 49 {
				kasni = -1
			}
			samoPopis(kasni)(w, r)
		}
		hv := letveHV(3)
		m.traje = func(r *http.Request) time.Duration {
			if r.URL.Path == putPostaje {
				return time.Hour
			}
			return time.Second
		}
		uv, sp, _ := uvoznikNaMrezi(m, append(madarskeLetve(), hv...))
		time.Sleep(45 * time.Minute)
		for krug := range 3 {
			pocetak := time.Now()
			if n := uv.PreuzmiSve(context.Background()); n != len(hv) {
				t.Errorf("krug %d: upisano %d, želim %d", krug+1, n, len(hv))
			}
			if d := time.Since(pocetak); d < 4*time.Minute {
				t.Fatalf("krug je trajao samo %s, pa :49 nije prošlo", d)
			}
			time.Sleep(time.Until(pocetak.Add(time.Hour)))
		}
		if m.upita[putPopisa] != 3 || len(sp.preuzimanja) != 3*len(hv) {
			t.Errorf("popis čitan %d puta u tri kruga, zabilježeno %d preuzimanja", m.upita[putPopisa], len(sp.preuzimanja))
		}

		m = &mreza{suti: map[string]time.Duration{hostVizugy: 30 * time.Second}, stranica: satiDanubeHIS}
		uv, _, _ = uvoznikNaMrezi(m, madarskeLetve())
		uv.PreuzmiSve(context.Background())
		if m.upita[putPopisa] != 0 {
			t.Error("popis Hrvatskih voda čitan je za krug bez letve s njega")
		}
	})
}

// Vodostaj s popisa za sat koji još nije prošao ne upisuje se, a ni
// preuzimanje se ne broji kao uspješno.
func TestPopisVecNosiIduciSat(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		time.Sleep(52 * time.Minute)
		uv, sp, dnevnik := uvoznikNaMrezi(&mreza{stranica: samoPopis(-1)}, nil)
		s := uv.Preuzmi(context.Background(), &letveHV(1)[0])
		const zeli = "stranica postaje ne radi, a na popisu Hrvatskih voda je tek vodostaj za 1. 1. 2000. u 02:00, koji još nije konačan, pa nije upisan"
		if s.Greska != zeli || s.Novih != 0 || len(sp.upisano) != 0 || len(sp.preuzimanja) != 0 {
			t.Errorf("stanje %+v, zabilježeno %d preuzimanja", s, len(sp.preuzimanja))
		}
		if !strings.Contains(strings.Join(*dnevnik, "\n"), zeli) {
			t.Errorf("dnevnik to ne kaže: %q", *dnevnik)
		}
	})
}

// Krug pokrenut u :57 pročita popis koji već nosi idući puni sat, a letva
// Hrvatskih voda dođe na red tek poslije tog sata. Vodostaj ni tada nije
// konačan, jer je pročitan prije, pa se ne upisuje.
func TestPopisProcitanPrijePunogSata(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		time.Sleep(57 * time.Minute)
		m := &mreza{suti: map[string]time.Duration{hostVizugy: 30 * time.Second, hostDanubeHIS: 20 * time.Second},
			stranica: samoPopis(-1)}
		hv := letveHV(1)
		uv, sp, _ := uvoznikNaMrezi(m, append(madarskeLetve(), hv...))
		pocetak := time.Now()
		uv.PreuzmiSve(context.Background())
		if puniSat := pocetak.Truncate(time.Hour).Add(time.Hour); !time.Now().After(puniSat) {
			t.Fatalf("krug je gotov u %s, prije punog sata", time.Now())
		}
		s, _ := uv.Stanje(hv[0].ID.String())
		const zeli = "stranica postaje ne radi, a na popisu Hrvatskih voda je tek vodostaj za 1. 1. 2000. u 02:00, koji još nije konačan, pa nije upisan"
		if s.Greska != zeli || len(sp.upisano) != 0 || len(sp.preuzimanja) != 0 {
			t.Errorf("stanje %+v, upisano %d, zabilježeno %d preuzimanja", s, len(sp.upisano), len(sp.preuzimanja))
		}
	})
}

// Kad stranica postaje radi, a na njoj nema nijednog očitanja, izvor je
// odgovorio: preuzimanje se bilježi, pa se šutnja uređaja može dokazati.
// Poruka ne kaže da stranica ne radi.
func TestPraznaTablicaIPopis(t *testing.T) {
	for kasni, zeli := range map[int]string{
		0:  "",
		80: "na stranici postaje nema očitanja, a zadnji vodostaj na popisu Hrvatskih voda je od 28. 12. 1999. u 17:00",
	} {
		t.Run(fmt.Sprintf("%d h", kasni), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				popis := samoPopis(kasni)
				uv, sp, _ := uvoznikNaMrezi(&mreza{stranica: func(w http.ResponseWriter, r *http.Request) {
					if r.URL.Path == putPostaje {
						fmt.Fprint(w, `<table><tr><th>VODOSTAJ</th></tr></table>`)
						return
					}
					popis(w, r)
				}}, nil)
				s := uv.Preuzmi(context.Background(), &letveHV(1)[0])
				if s.Greska != zeli || s.Novih != 1 {
					t.Errorf("stanje %+v, želim poruku %q", s, zeli)
				}
				if kad := time.Now().Truncate(time.Hour).Add(-time.Duration(kasni) * time.Hour); !zadnjeZabiljezeno(t, sp).Equal(kad) {
					t.Errorf("zabilježeno zadnje očitanje %s, želim %s", zadnjeZabiljezeno(t, sp), kad)
				}
			})
		})
	}
}

// Kad popis na početku kruga ne odgovori, traži se još jednom čim ga prva
// letva zatreba, pa letve svejedno dobiju vodostaj.
func TestPopisSePonoviKadZatreba(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		pocetak := time.Now()
		m := &mreza{stranica: samoPopis(0), traje: func(r *http.Request) time.Duration {
			if r.URL.Path == putPostaje || time.Since(pocetak) < 20*time.Second {
				return time.Hour
			}
			return time.Second
		}}
		letve := letveHV(3)
		uv, sp, _ := uvoznikNaMrezi(m, letve)
		if n := uv.PreuzmiSve(context.Background()); n != len(letve) || len(sp.preuzimanja) != len(letve) {
			t.Errorf("upisano %d, zabilježeno %d preuzimanja, želim po %d", n, len(sp.preuzimanja), len(letve))
		}
		if m.upita[putPopisa] != 2 {
			t.Errorf("popis tražen %d puta, želim 2", m.upita[putPopisa])
		}
	})
}

// Kad šute i stranice postaja i popis, krug čeka dvije letve i popis dvaput:
// na početku i kad ga prva letva zatreba.
func TestPopisKojiSutiCekaSeDvaput(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := &mreza{suti: map[string]time.Duration{hostHV: 20 * time.Second}}
		letve := letveHV(6)
		uv, _, dnevnik := uvoznikNaMrezi(m, letve)
		pocetak := time.Now()
		uv.PreuzmiSve(context.Background())
		if d := time.Since(pocetak); d != 96*time.Second {
			t.Errorf("krug je trajao %s, želim 96 s", d)
		}
		if m.upita[putPopisa] != 2 || m.upita[putPostaje] != 2*SporIzvorNakon {
			t.Errorf("upita %v", m.upita)
		}
		for i := range letve {
			if s, _ := uv.Stanje(letve[i].ID.String()); s.Greska == "" {
				t.Errorf("letva %d bez greške", i+1)
			}
		}
		if n := strings.Count(strings.Join(*dnevnik, "\n"), "popis postaja Hrvatskih voda:"); n != 2 {
			t.Errorf("popis je u dnevniku %d puta, želim dvaput", n)
		}
	})
}

// Vodostaj s popisa stariji od dva sata upiše se, ali to nije uspješno
// preuzimanje: letva kaže od kada je, a trag preuzimanja ne nastaje.
func TestStariVodostajSPopisa(t *testing.T) {
	for _, s := range []struct {
		kasni, minuta int
		greska        string
	}{
		{kasni: 0, minuta: 45},
		{kasni: 1, minuta: 45},
		{kasni: 2, minuta: 1, greska: "stranica postaje ne radi, a zadnji vodostaj na popisu Hrvatskih voda je od 31. 12. 1999. u 23:00"},
		{kasni: 5, minuta: 45, greska: "stranica postaje ne radi, a zadnji vodostaj na popisu Hrvatskih voda je od 31. 12. 1999. u 20:00"},
	} {
		t.Run(fmt.Sprintf("%d h %d min", s.kasni, s.minuta), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				time.Sleep(time.Duration(s.minuta) * time.Minute)
				uv, sp, dnevnik := uvoznikNaMrezi(&mreza{stranica: samoPopis(s.kasni)}, nil)
				st := uv.Preuzmi(context.Background(), &letveHV(1)[0])
				if st.Greska != s.greska || st.Novih != 1 || len(sp.upisano) != 1 {
					t.Errorf("stanje %+v, želim grešku %q i jedan upisan vodostaj", st, s.greska)
				}
				if uspjelo := s.greska == ""; uspjelo != (len(sp.preuzimanja) == 1) {
					t.Errorf("zabilježeno %d preuzimanja uz grešku %q", len(sp.preuzimanja), st.Greska)
				}
				if z := strings.Join(*dnevnik, "\n"); s.greska != "" && !strings.Contains(z, s.greska) {
					t.Errorf("dnevnik ne kaže da je vodostaj star:\n%s", z)
				}
			})
		})
	}
}
