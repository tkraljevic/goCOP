package web

import (
	"bytes"
	"context"
	"database/sql"
	"html/template"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
	"gocop/internal/service"
	"gocop/web"
)

// danNule je dan jutra u testovima: 9. 10. 2026. u ponoć po zagrebačkom vremenu.
var danNule = time.Date(2026, 10, 9, 0, 0, 0, 0, models.Zagreb)

// nizOd puni satni niz od (dana prije danNule) do ponoći danNule vrijednošću
// koju daje f(sati od početka).
func nizOd(danaPrije int, f func(h int) float64) map[int64]float64 {
	pocetak := danNule.AddDate(0, 0, -danaPrije).Unix() / 3600
	kraj := danNule.Unix() / 3600
	niz := map[int64]float64{}
	for h := pocetak; h < kraj; h++ {
		niz[h] = f(int(h - pocetak))
	}
	return niz
}

// nulaDunava slaže ulaz za sloziNulu: letve istog toka s kilometrima.
func nulaDunava(rkm map[string]float64) NulaProfila {
	n := NulaProfila{Dan: danNule, Voda: map[string]string{}, Rkm: rkm, Naziv: map[string]string{}}
	for l := range rkm {
		n.Voda[l] = "Dunav"
		n.Naziv[l] = strings.ToUpper(l[:1]) + l[1:]
	}
	return n
}

// Siga 2026.: mjerilo dva tjedna stoji na 19 cm, a Batina i Aljmaš padaju.
// Takva letva crtala bi grbu na nuli, pa s profila ide uz napomenu; susjedi
// ostaju.
func TestMjeriloKojeStojiIspadaKadSeSusjediMicu(t *testing.T) {
	pada := func(h int) float64 { return -90 - float64(h)/10 }
	nizovi := map[string]map[int64]float64{
		"gornja":  nizOd(30, pada),
		"zapela":  nizOd(20, func(h int) float64 { return map[bool]float64{true: 40 - float64(h)/5, false: 19}[h < 105] }),
		"donja":   nizOd(30, pada),
		"zapela2": nizOd(20, func(h int) float64 { return 25 + float64(h%2) }),
	}
	n := sloziNulu(nizovi, nulaDunava(map[string]float64{"gornja": 1425, "zapela": 1412, "zapela2": 1393, "donja": 1380}), nil)
	for _, l := range []string{"zapela", "zapela2"} {
		if _, ima := n.Cm[l]; ima || !strings.HasPrefix(n.Razlog[l], "mjerni uređaj od ") {
			t.Errorf("%s: nula %v, razlog %q", l, n.Cm[l], n.Razlog[l])
		}
	}
	if !strings.Contains(n.Razlog["zapela"], "stalno pokazuje 19 cm") {
		t.Errorf("razlog bez vrijednosti i dana: %q", n.Razlog["zapela"])
	}
	for _, l := range []string{"gornja", "donja"} {
		if _, ima := n.Cm[l]; !ima || n.Razlog[l] != "" {
			t.Errorf("%s ispala: %q", l, n.Razlog[l])
		}
	}
}

// Aljmaš 9. 10. 2026.: četiri dana unutar centimetra dok je Batina pala
// osam. Dunav pod usporom miruje — to nije kvar, letva ostaje na profilu.
func TestMirniDunavPodUsporomNijeKvar(t *testing.T) {
	nizovi := map[string]map[int64]float64{
		"batina":  nizOd(30, func(h int) float64 { return -100 - float64(h)/12 }),
		"aljmas":  nizOd(30, func(h int) float64 { return map[bool]float64{true: -100 - float64(h)/12, false: -117}[h < 26*24] }),
		"vukovar": nizOd(30, func(h int) float64 { return -90 - float64(h)/15 }),
	}
	n := sloziNulu(nizovi, nulaDunava(map[string]float64{"batina": 3, "aljmas": 2, "vukovar": 1}), nil)
	if _, ima := n.Cm["aljmas"]; !ima || n.Razlog["aljmas"] != "" {
		t.Errorf("Aljmaš ispao: %q", n.Razlog["aljmas"])
	}
}

// Kad se ni susjedi ne miču, mirno mjerilo je mirna voda, a ne kvar.
func TestMirnaVodaNijeKvar(t *testing.T) {
	mirno := func(h int) float64 { return -100 }
	nizovi := map[string]map[int64]float64{"a": nizOd(30, mirno), "b": nizOd(30, mirno), "c": nizOd(30, mirno)}
	n := sloziNulu(nizovi, nulaDunava(map[string]float64{"a": 3, "b": 2, "c": 1}), nil)
	if len(n.Razlog) != 0 || len(n.Cm) != 3 {
		t.Errorf("mirna voda: nule %v, razlozi %v", n.Cm, n.Razlog)
	}
}

// Moslavina 2026.: nakon pet dana bez mjerenja letva nastavi 31 cm niže, a
// susjedi su mirni. Nula iz starih dana crtala bi udubinu; letva čeka nove dane.
// Kad ih skupi dovoljno, nula se računa samo od prekida.
func TestPrekidSaSkokomRacunaNuluOdPrekida(t *testing.T) {
	sPrekidom := func(prijeDana int) map[int64]float64 {
		niz := nizOd(30, func(h int) float64 { return -95 })
		kraj := danNule.Unix() / 3600
		for h := kraj - int64(prijeDana*24) - 5*24; h < kraj-int64(prijeDana*24); h++ {
			delete(niz, h)
		}
		for h := kraj - int64(prijeDana*24); h < kraj; h++ {
			niz[h] = -127
		}
		return niz
	}
	mirno := nizOd(30, func(h int) float64 { return -150 })
	n := sloziNulu(map[string]map[int64]float64{"m": sPrekidom(2), "d": mirno},
		nulaDunava(map[string]float64{"m": 2, "d": 1}), nil)
	if _, ima := n.Cm["m"]; ima || !strings.Contains(n.Razlog["m"], "nije mjerio od ") || !strings.Contains(n.Razlog["m"], "32 cm manje") {
		t.Errorf("kratko nakon prekida: nula %v, razlog %q", n.Cm["m"], n.Razlog["m"])
	}
	n = sloziNulu(map[string]map[int64]float64{"m": sPrekidom(15), "d": mirno},
		nulaDunava(map[string]float64{"m": 2, "d": 1}), nil)
	if n.Cm["m"] != -127 || n.Razlog["m"] != "" {
		t.Errorf("dovoljno dana nakon prekida: nula %v, razlog %q", n.Cm["m"], n.Razlog["m"])
	}
}

// Siga i Petreš 2026.: mjerni uređaj je stajao dok je voda bila ispod njega,
// a susjedi su padali; onda je voda opet došla do mjerila. Medijan iz dana
// stajanja bio bi dno mjerila, pa letva čeka nove dane, a kad ih skupi
// dovoljno, nula se računa tek od pomaka, za cijeli tok iz istih dana.
func TestStajanjePaPomakRacunaNuluOdPomaka(t *testing.T) {
	tok := func(stojiSati int) (map[string]map[int64]float64, NulaProfila) {
		susjed := func(h int) float64 {
			if h < stojiSati {
				return -90 - float64(h)/10
			}
			return -90 - float64(stojiSati)/10 + float64(h-stojiSati)/5
		}
		nizovi := map[string]map[int64]float64{
			"gornja": nizOd(30, susjed),
			"siga": nizOd(30, func(h int) float64 {
				if h < stojiSati {
					return 19
				}
				return 21 + float64(h-stojiSati)/5 // voda je došla do mjerila
			}),
			"donja": nizOd(30, susjed),
		}
		return nizovi, sloziNulu(nizovi, nulaDunava(map[string]float64{"gornja": 1425, "siga": 1412, "donja": 1393}), nil)
	}
	_, n := tok(20 * 24)
	if _, ima := n.Cm["siga"]; ima || !strings.HasPrefix(n.Razlog["siga"], "mjerni uređaj je do ") ||
		!strings.Contains(n.Razlog["siga"], "stalno pokazivao 19 cm") ||
		!strings.HasSuffix(n.Razlog["siga"], "kad skupi 14 dana novih mjerenja") {
		t.Errorf("kratko nakon stajanja: nula %v, razlog %q", n.Cm["siga"], n.Razlog["siga"])
	}
	if _, ima := n.Cm["gornja"]; !ima {
		t.Errorf("susjed je ispao: %q", n.Razlog["gornja"])
	}
	nizovi, n := tok(14 * 24)
	pomak := danNule.AddDate(0, 0, -30).Unix()/3600 + 14*24
	nakon := map[int64]float64{}
	for h, v := range nizovi["siga"] {
		if h >= pomak {
			nakon[h] = v
		}
	}
	zeli, _ := medijanSati(nakon)
	if n.Razlog["siga"] != "" || n.Cm["siga"] != zeli || n.Cm["siga"] <= 19 {
		t.Errorf("dovoljno dana nakon pomaka: nula %v (želi %v), razlog %q", n.Cm["siga"], zeli, n.Razlog["siga"])
	}
	if od := n.Od["Dunav"].Unix() / 3600; od != pomak {
		t.Errorf("nula toka nije iz istih dana: od %v", n.Od["Dunav"])
	}
}

// Stajanje je samo završeno razdoblje od barem šest dana; ono koje traje do
// zadnjeg mjerenja i kratko zastajanje nisu stajanje
func TestZadnjeStajanje(t *testing.T) {
	for opis, niz := range map[string]map[int64]float64{
		"prazan niz":        {},
		"stoji do kraja":    nizOd(10, func(h int) float64 { return 19 }),
		"kratko zastajanje": nizOd(10, func(h int) float64 { return map[bool]float64{true: 19, false: float64(h)}[h < 100] }),
	} {
		if s, ok := zadnjeStajanje(niz); ok {
			t.Errorf("%s: stajanje %+v", opis, s)
		}
	}
	s, ok := zadnjeStajanje(nizOd(10, func(h int) float64 { return map[bool]float64{true: 25 + float64(h%2), false: float64(h)}[h < 200] }))
	if !ok || s.Cm != 25 || s.Nakon-s.Od != 200 || s.Do != s.Nakon-1 {
		t.Errorf("stajanje na 25 do 26 cm: %+v, %v", s, ok)
	}
}

// Mađarska letva ima cijeli mjesec, s valom na početku, a naša tek zadnjih
// 20 dana. Nula obiju računa se iz istih dana, pa voda koja se jednako mijenja
// stoji na profilu jednako.
func TestNulaIzIstihDanaNaCijelomToku(t *testing.T) {
	voda := func(h int) float64 { // val prvih 10 dana, zatim jednoliki pad
		if h < 10*24 {
			return 40
		}
		return -100 - float64(h-10*24)/10
	}
	madjarska := nizOd(30, voda)
	nasa := nizOd(20, func(h int) float64 { return voda(h+10*24) + 7 })
	n := sloziNulu(map[string]map[int64]float64{"hu": madjarska, "hr": nasa},
		nulaDunava(map[string]float64{"hu": 2, "hr": 1}), nil)
	if n.Cm["hr"]-n.Cm["hu"] != 7 {
		t.Errorf("nule %v: različiti dani daju različitu nulu", n.Cm)
	}
	if k := n.NulaKratko("Dunav"); k != "od 19. 9." {
		t.Errorf("razdoblje nule %q", k)
	}
}

// Letva s mjerenjima kraćim od dva tjedna ne skraćuje nulu cijelom toku: čeka.
func TestKratkiNizCekaNulu(t *testing.T) {
	n := sloziNulu(map[string]map[int64]float64{
		"stara":  nizOd(30, func(h int) float64 { return 10 }),
		"nova":   nizOd(10, func(h int) float64 { return 20 }),
		"prazna": {},
	}, nulaDunava(map[string]float64{"stara": 2, "nova": 1, "prazna": 0}), nil)
	if _, ima := n.Cm["nova"]; ima || !strings.HasPrefix(n.Razlog["nova"], "mjeri tek od 29. 9.,") {
		t.Errorf("nova: %v %q", n.Cm["nova"], n.Razlog["nova"])
	}
	if n.Cm["stara"] != 10 || n.NulaKratko("Dunav") != "zadnjih 30 dana" {
		t.Errorf("stara %v, razdoblje %q", n.Cm["stara"], n.NulaKratko("Dunav"))
	}
	if _, ima := n.Razlog["prazna"]; ima {
		t.Error("letva bez ijednog mjerenja nije ni izostavljena: nema je")
	}
}

// Letva s premalo dana unutar zajedničkih dana nema nulu.
func TestPremaloDanaUZajednickojNuli(t *testing.T) {
	rijetka := map[int64]float64{}
	pocetak := danNule.AddDate(0, 0, -20).Unix() / 3600
	for d := int64(0); d < 5; d++ {
		rijetka[pocetak+d*24] = 5
	}
	n := sloziNulu(map[string]map[int64]float64{"r": rijetka, "s": nizOd(20, func(int) float64 { return 1 })},
		nulaDunava(map[string]float64{"r": 2, "s": 1}), nil)
	if n.Razlog["r"] != "premalo mjerenja da bi se letva prikazala na profilu" {
		t.Errorf("rijetka: %q", n.Razlog["r"])
	}
}

// Akumulacija zadržava svoju nulu i ne ulazi u zajedničke dane toka.
func TestAkumulacijaZadrzavaSvojuNulu(t *testing.T) {
	n := sloziNulu(map[string]map[int64]float64{
		"gvb-x": nizOd(8, func(int) float64 { return 14800 }),
		"r":     nizOd(30, func(int) float64 { return 3 }),
	}, nulaDunava(map[string]float64{"gvb-x": 2, "r": 1}), map[string]bool{"gvb-x": true})
	if n.Cm["gvb-x"] != 14800 || n.Cm["r"] != 3 || len(n.Razlog) != 0 {
		t.Errorf("akumulacija: %v %v", n.Cm, n.Razlog)
	}
}

// Napomena ispod crteža nabraja izostavljene letve toka redom niz tok, a
// natpis nule kaže iz kojih je dana.
func TestOpisiIzostavljenihINatpisNule(t *testing.T) {
	n := NulaProfila{Dan: danNule,
		Razlog: map[string]string{"petres": "mjerni uređaj stoji na 25 cm od 26. 9.", "siga": "mjerni uređaj stoji na 19 cm od 25. 9.", "vrbovka": "x"},
		Voda:   map[string]string{"petres": "Dunav", "siga": "Dunav", "vrbovka": "Drava"},
		Rkm:    map[string]float64{"petres": 1393, "siga": 1412.2, "vrbovka": 100},
		Naziv:  map[string]string{"petres": "Petreš", "siga": "Siga", "vrbovka": "Vrbovka"},
		Od:     map[string]time.Time{"Dunav": time.Date(2026, 9, 20, 21, 0, 0, 0, models.Zagreb)},
	}
	p := &UzduzniProfil{}
	n.opisi(p, "Dunav")
	if len(p.Izostavljeno) != 2 || !strings.HasPrefix(p.Izostavljeno[0], "Siga — mjerni uređaj stoji na 19 cm") ||
		!strings.HasPrefix(p.Izostavljeno[1], "Petreš — ") {
		t.Errorf("izostavljeno %q", p.Izostavljeno)
	}
	if p.NulaNaziv() != "voda od 20. 9." {
		t.Errorf("natpis nule %q", p.NulaNaziv())
	}
	if (&UzduzniProfil{}).NulaNaziv() != "voda zadnjih 30 dana" {
		t.Error("prazan profil: zadani natpis nule")
	}
}

// svgProfila crta profil predloškom, kako ga vidi stranica.
func svgProfila(t *testing.T, p *UzduzniProfil) string {
	t.Helper()
	predlosci, err := fs.Sub(web.Files, "templates")
	if err != nil {
		t.Fatal(err)
	}
	tmpl, err := template.New("base.html").Funcs(templateFuncs()).ParseFS(predlosci, DijeloviPredloska("prognoze.html")...)
	if err != nil {
		t.Fatal(err)
	}
	var crtez bytes.Buffer
	if err := tmpl.ExecuteTemplate(&crtez, "uzduzniProfil", p); err != nil {
		t.Fatal(err)
	}
	return crtez.String()
}

// Crtež piše natpis nule iz profila, a stranica napomenu o izostavljenim
// letvama.
func TestStranicaPiseRazdobljeNuleIIzostavljene(t *testing.T) {
	a, b := letvaProfila("a", 400, 130, 50), letvaProfila("b", 300, 120, 50)
	p := crtajUzduzni("Dunav", []LetvaProfila{a, b}, nil)
	p.NulaKratko, p.Izostavljeno = "od 20. 9.", []string{"Srednja letva — mjerni uređaj stoji na 100 cm od 1. 10."}
	if !strings.Contains(svgProfila(t, p), "voda od 20. 9. (medijan)") {
		t.Error("natpis nule na crtežu nije iz profila")
	}
	// Kad nula ne stane u crtež, natpis u kutu zove je isto.
	a.UobicajenoCm, b.UobicajenoCm, a.Pragovi, b.Pragovi = 400, 400, nil, nil
	p = crtajUzduzni("Dunav", []LetvaProfila{a, b}, nil)
	p.NulaKratko = "od 20. 9."
	if !strings.Contains(svgProfila(t, p), "↑ voda od 20. 9. (0) je iznad crteža") {
		t.Errorf("napomena %q", p.NulaNapomena())
	}
	src, err := fs.ReadFile(web.Files, "templates/prognoze.html")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(src), "Izostavljeno s profila:") || !strings.Contains(string(src), `data-nula="{{$p.NulaKratko}}"`) {
		t.Error("stranica ne piše izostavljene letve ili razdoblje nule za oblačić")
	}
}

// probnaArhivaNula pravi arhivu s tablicama koje čitanje traži i satnim
// vrijednostima zadanim kao letva → velicina → sat → vrijednost.
func probnaArhivaNula(t *testing.T, vrijednosti map[string]map[string]map[time.Time]float64) *repository.ArhivaRepository {
	t.Helper()
	put := filepath.Join(t.TempDir(), "vodostaji.db")
	a, err := sql.Open("sqlite", put)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.Exec(`
		CREATE TABLE nizovi (id INTEGER PRIMARY KEY, sliv TEXT NOT NULL DEFAULT 'drava',
			letva TEXT NOT NULL, izvor TEXT NOT NULL, velicina TEXT NOT NULL, vrsta TEXT NOT NULL,
			od TEXT NOT NULL DEFAULT '', do TEXT NOT NULL DEFAULT '', zapisa INTEGER NOT NULL DEFAULT 0);
		CREATE TABLE spoj (letva TEXT NOT NULL, velicina TEXT NOT NULL, korak TEXT NOT NULL,
			vrijeme INTEGER NOT NULL, vrijednost REAL NOT NULL, izvor TEXT NOT NULL,
			vrsta TEXT NOT NULL DEFAULT 'trenutna', tocnost REAL NOT NULL DEFAULT 0,
			PRIMARY KEY (letva, velicina, korak, vrijeme)) WITHOUT ROWID;`); err != nil {
		t.Fatal(err)
	}
	for letva, po := range vrijednosti {
		for velicina, sati := range po {
			for kad, v := range sati {
				if _, err := a.Exec(`INSERT INTO spoj (letva, velicina, korak, vrijeme, vrijednost, izvor) VALUES (?, ?, 'satni', ?, ?, 'proba')`,
					letva, velicina, kad.Unix(), v); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	a.Close()
	arh, err := repository.OpenArhiva(put)
	if err != nil || arh == nil {
		t.Fatalf("arhiva: %v", err)
	}
	t.Cleanup(func() { arh.Close() })
	return arh
}

// Nula se slaže iz arhive i očitanja: očitanje istog sata ima prednost,
// akumulacija se čita kao kota, letva izvan registra nema niza, a niz se
// čita jednom na dan, osim kad čitanje nije uspjelo.
func TestMjesecniNiziIzArhiveIOcitanja(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "nula.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer baza.Close()
	rec := ledger.New(baza, "test")
	stanice := repository.NewStationRepository(baza, rec)
	ocitanja := repository.NewReadingRepository(baza, rec)
	ctx := context.Background()
	postaje := map[string]models.Station{}
	for _, kod := range []string{"primjerovo", "gvb-primjer"} {
		st := models.Station{ID: uuid.New(), Code: kod, Name: kod, Watercourse: "Primjerica", Stationing: "rkm 10,0"}
		if err := stanice.CreateStation(ctx, &st); err != nil {
			t.Fatal(err)
		}
		postaje[kod] = st
	}
	sat := func(danaPrije, h int) time.Time {
		return danNule.AddDate(0, 0, -danaPrije).Add(time.Duration(h) * time.Hour)
	}
	for d := 1; d <= 10; d++ {
		cm := 50 + d
		if err := ocitanja.Create(ctx, &models.Reading{StationID: postaje["primjerovo"].ID.String(), MeasuredAt: sat(d, 7).UTC(), LevelCm: &cm, Source: "RUČNO"}); err != nil {
			t.Fatal(err)
		}
	}
	arhiva := map[string]map[string]map[time.Time]float64{
		"primjerovo":  {"vodostaj": {sat(1, 7): 999, sat(20, 7): 30}},
		"gvb-primjer": {"kota": {sat(2, 0): 14800}, "vodostaj": {sat(2, 0): 1}},
	}
	h := &PrognozeHandler{readings: service.NewReadingService(ocitanja, stanice, nil, nil, nil)}
	h.SetArhiva(func() *repository.ArhivaRepository { return probnaArhivaNula(t, arhiva) })
	nizovi := h.mjesecniNizovi(ctx, postaje, []string{"primjerovo", "gvb-primjer", "nepoznata"}, danNule)
	p := nizovi["primjerovo"]
	if len(p) != 11 || p[sat(1, 7).Unix()/3600] != 51 || p[sat(20, 7).Unix()/3600] != 30 {
		t.Errorf("niz letve: %v", p)
	}
	if g := nizovi["gvb-primjer"]; len(g) != 1 || g[sat(2, 0).Unix()/3600] != 14800 {
		t.Errorf("akumulacija mora čitati kotu: %v", g)
	}
	if _, ima := nizovi["nepoznata"]; ima {
		t.Error("letva izvan registra ne smije imati niz")
	}
	// Isti dan: niz se ne čita iznova, ni kad arhive više nema.
	h.SetArhiva(func() *repository.ArhivaRepository { return nil })
	if drugi := h.mjesecniNizovi(ctx, postaje, []string{"primjerovo"}, danNule); len(drugi["primjerovo"]) != 11 {
		t.Errorf("drugo čitanje istog dana: %v", drugi)
	}
	// Novi dan bez arhive: samo očitanja.
	if sutra := h.mjesecniNizovi(ctx, postaje, []string{"primjerovo"}, danNule.AddDate(0, 0, 1)); len(sutra["primjerovo"]) != 10 {
		t.Errorf("bez arhive samo očitanja: %v", sutra)
	}
	n := h.mjesecno(ctx, postaje, []string{"primjerovo"}, danNule.AddDate(0, 0, 1))
	if n.Rkm["primjerovo"] != 10 || n.Naziv["primjerovo"] != "primjerovo" || !strings.HasPrefix(n.Razlog["primjerovo"], "mjeri tek od") {
		t.Errorf("nula: %+v", n)
	}
	// Greška čitanja ne ruši profil: letva ostaje bez niza.
	zatvorena, err := db.OpenDB(filepath.Join(t.TempDir(), "zatvorena.db"))
	if err != nil {
		t.Fatal(err)
	}
	zatvorena.Close()
	bezBaze := &PrognozeHandler{readings: service.NewReadingService(repository.NewReadingRepository(zatvorena, rec), nil, nil, nil, nil)}
	if n, err := bezBaze.satniNizLetve(ctx, postaje, "primjerovo", danNule); err == nil || len(n) != 0 {
		t.Errorf("čitanje iz zatvorene baze mora javiti grešku: %v, %v", n, err)
	}
	poSatu := map[int64]float64{}
	if err := dodajIzArhive(ctx, probnaArhivaNula(t, nil), models.Station{Code: "primjerovo"}, danNule.AddDate(0, 0, -30), danNule, poSatu); err != nil {
		t.Errorf("prazna arhiva nije greška: %v", err)
	}
	prekinut, prekini := context.WithCancel(ctx)
	prekini()
	if err := dodajIzArhive(prekinut, probnaArhivaNula(t, nil), models.Station{Code: "primjerovo"}, danNule.AddDate(0, 0, -30), danNule, poSatu); err == nil {
		t.Error("prekinuto čitanje arhive mora javiti grešku")
	}
	if err := dodajIzArhive(ctx, nil, models.Station{Code: "primjerovo"}, danNule.AddDate(0, 0, -30), danNule, poSatu); err != nil {
		t.Errorf("računalo bez arhive: %v", err)
	}
	if len(poSatu) != 0 {
		t.Errorf("greška čitanja: %v", poSatu)
	}

	// Niz koji se nije dao pročitati ne pamti se: kad je baza prvi put bila
	// nedostupna, iduće otvaranje istog dana čita iznova i profil se vrati.
	k := &PrognozeHandler{readings: service.NewReadingService(repository.NewReadingRepository(zatvorena, rec), nil, nil, nil, nil)}
	if prvi := k.mjesecniNizovi(ctx, postaje, []string{"primjerovo"}, danNule); len(prvi) != 0 {
		t.Errorf("iz zatvorene baze nema niza: %v", prvi)
	}
	k.readings = service.NewReadingService(ocitanja, stanice, nil, nil, nil)
	if drugi := k.mjesecniNizovi(ctx, postaje, []string{"primjerovo"}, danNule); len(drugi["primjerovo"]) != 10 {
		t.Errorf("nakon neuspjelog čitanja isti dan mora čitati iznova: %v", drugi)
	}
}

// Svaki dan vrijedi jednako u nuli profila: dan s jednim jutarnjim ručnim
// očitanjem koliko i dan s 24 satna, a vrijednost dana je medijan njegovih
// očitanja. Na izmišljenoj letvi uređaj 14 dana ne radi, pa je upisano samo
// jutarnje očitanje (100 ili 102 cm). Zatim 16 dana mjeri svaki sat: dan na
// 150, dan na 160 i 14 dana visoke vode oko 200 cm. Ta dva dana su srednja,
// pa je nula 155. Da se broji svako očitanje, satni dani prevagnu i nula ode
// na visoku vodu.
//
// Dan na 150 zatim u dva sata dobije kriva očitanja uređaja, −250 i −40 cm.
// Medijan dana ostaje 150, pa se ni nula ne pomakne. Srednjak dana dao bi
// nulu oko 143, a najmanja vrijednost dana 131.
func TestNulaSvakiDanVrijediJednako(t *testing.T) {
	pocetak := danNule.AddDate(0, 0, -30)
	sat := func(dan, h int) int64 {
		return pocetak.AddDate(0, 0, dan).Add(time.Duration(h)*time.Hour).Unix() / 3600
	}
	letva := map[int64]float64{}
	satni := func(dan int, cm func(h int) float64) {
		for h := range 24 {
			letva[sat(dan, h)] = cm(h)
		}
	}
	for d := range 14 {
		letva[sat(d, 7)] = 100 + float64(d%2)*2 // jutarnje ručno, 100 ili 102 cm
	}
	satni(14, func(int) float64 { return 150 })
	satni(15, func(int) float64 { return 160 })
	for d := 16; d < 30; d++ {
		satni(d, func(h int) float64 { return 200 + float64(h%10) })
	}
	nula := func() NulaProfila {
		nizovi := map[string]map[int64]float64{"gornja": nizOd(30, func(h int) float64 { return 200 + float64(h%3) }), "letva": letva}
		return sloziNulu(nizovi, nulaDunava(map[string]float64{"gornja": 1420, "letva": 1400}), nil)
	}
	n := nula()
	if n.Cm["letva"] != 155 || n.Cm["gornja"] != 201 || n.Razlog["letva"] != "" {
		t.Fatalf("nula %v, razlog %q; želim letvu na 155 i gornju na 201 cm", n.Cm, n.Razlog["letva"])
	}
	letva[sat(14, 5)], letva[sat(14, 6)] = -250, -40 // dva kriva očitanja uređaja
	if n := nula(); n.Cm["letva"] != 155 {
		t.Errorf("kriva očitanja srednjeg dana pomaknula su nulu na %v", n.Cm["letva"])
	}
	// razdoblje bez ijednog očitanja nema medijan
	if m, ok := medijanOd(letva, sat(40, 0), sat(41, 0)); ok || m != 0 {
		t.Errorf("prazno razdoblje: %v, %v", m, ok)
	}
}

// Nula profila čita ista očitanja kao jutarnja crta. Srednjoj je mjerni
// uređaj od ponoći do 8 h javljao 1400 cm: sito te sate izbacuje, pa ne
// ulaze ni u nulu, ni kad ih arhiva već ima. Sat koji je samo u arhivi
// ostaje. Ručna procjena ne ulazi kakva jest. Kad je u istom satu i
// automatsko i ručno očitanje, vrijedi ručno, kao i za jutro.
func TestNulaProfilaCitaMjerenja(t *testing.T) {
	dan := time.Date(2026, 10, 12, 0, 0, 0, 0, models.Zagreb)
	r := novaRijekaSKvarom(t)
	r.satno("srednja", dan.Add(-40*time.Hour), dan.Add(11*time.Hour), uKvaru(dan, dan.Add(8*time.Hour)))
	r.satno("gornja", dan.Add(-40*time.Hour), dan.Add(11*time.Hour), mirno(60))
	r.upisi("srednja", dan.Add(9*time.Hour+15*time.Minute), 117, models.ReadingSourceManual)
	procjena := 540
	if err := r.ocitanja.Create(context.Background(), &models.Reading{StationID: r.postaje["srednja"].ID.String(),
		MeasuredAt: dan.Add(10*time.Hour + 30*time.Minute), LevelCm: &procjena, VrstaBiljeske: models.BiljeskaProcjena,
		Source: models.ReadingSourceManual}); err != nil {
		t.Fatal(err)
	}
	sat := func(h int) int64 { return dan.Add(time.Duration(h)*time.Hour).Unix() / 3600 }
	ctx, sutra := context.Background(), dan.AddDate(0, 0, 1)
	// noćna arhiva ne izdvaja lažni skok, pa ima i sate kvara
	arh := probnaArhivaNula(t, map[string]map[string]map[time.Time]float64{"srednja": {"vodostaj": {
		dan.Add(2 * time.Hour): 1400, dan.Add(4 * time.Hour): 1400, dan.Add(-60 * time.Hour): 120}}})
	r.h.arhiva = func() *repository.ArhivaRepository { return arh }

	bezSita := &PrognozeHandler{readings: r.h.readings, arhiva: r.h.arhiva}
	if n, err := bezSita.satniNizLetve(ctx, r.postaje, "srednja", sutra); err != nil || n[sat(4)] != 1400 {
		t.Fatalf("bez sita niz %v (%v): proba ne pokazuje grešku", n[sat(4)], err)
	}
	n, err := r.h.satniNizLetve(ctx, r.postaje, "srednja", sutra)
	for _, h := range []int{2, 4} {
		if v, ima := n[sat(h)]; ima || err != nil {
			t.Errorf("sat kvara %d h u nizu nule: %v, %v", h, v, err)
		}
	}
	if n[sat(9)] != 117 || n[sat(10)] != 120 || n[sat(-5)] != 120 || n[sat(-60)] != 120 {
		t.Errorf("niz nule: 9 h %v (želim ručno 117), 10 h %v (želim 120, bez procjene), −5 h %v, −60 h iz arhive %v",
			n[sat(9)], n[sat(10)], n[sat(-5)], n[sat(-60)])
	}
}

// U istom satu vrijedi ručno očitanje pred automatskim, kojim god redom
// stigla, a od dva ista ono ranije u satu. Očitanje bez vodostaja ne
// zauzima sat.
func TestDodajOcitanjaUIstomSatu(t *testing.T) {
	sat := danNule.Add(7 * time.Hour)
	ocitanje := func(min, cm int, izvor string) models.Reading {
		return models.Reading{MeasuredAt: sat.Add(time.Duration(min) * time.Minute), LevelCm: &cm, Source: izvor}
	}
	auto, rucno := ocitanje(0, 130, models.ReadingSourceImport), ocitanje(17, 150, models.ReadingSourceManual)
	kasnijeAuto, kasnijeRucno := ocitanje(40, 135, models.ReadingSourceImport), ocitanje(45, 152, models.ReadingSourceManual)
	prazno := models.Reading{MeasuredAt: sat.Add(5 * time.Minute), Source: models.ReadingSourceManual}
	for _, tc := range []struct {
		ime  string
		rs   []models.Reading
		zeli float64
	}{
		{"ručno pa automatsko", []models.Reading{rucno, auto}, 150},
		{"automatsko pa ručno", []models.Reading{auto, rucno}, 150},
		{"dva automatska", []models.Reading{kasnijeAuto, auto}, 130},
		{"dva ručna", []models.Reading{kasnijeRucno, rucno}, 150},
		{"ručno bez vodostaja", []models.Reading{prazno, auto}, 130},
	} {
		poSatu := map[int64]float64{sat.Unix() / 3600: 100}
		dodajOcitanja(tc.rs, poSatu)
		if len(poSatu) != 1 || poSatu[sat.Unix()/3600] != tc.zeli {
			t.Errorf("%s: %v, želim %g", tc.ime, poSatu, tc.zeli)
		}
	}
}
