package analiza

import (
	"context"
	"database/sql"
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"gocop/internal/arhiva"
	"gocop/internal/models"
	"gocop/internal/prognoza"
)

// Sve vrijednosti u testovima su izmišljene, a letve i susjedi zadani su
// testom, ne iz programa.

// nizProbe slaže izmjereni vodostaj letve iz sekundi očitanja; očitanja u
// kvaru su loša, a −1 znači da lošeg nema.
func nizProbe(letva string, dobra []int64, losa ...int64) *izmjereno {
	sva := map[int64]float64{}
	m := &izmjereno{kljuc: kljucNiza{letva, "vodostaj"}, lose: map[int64]bool{}}
	for _, t := range dobra {
		sva[t] = 1
	}
	for _, t := range losa {
		if t != -1 {
			sva[t], m.lose[t] = 1, true
		}
	}
	m.kad = prognoza.KadSata(sva)
	m.redom = slices.Sorted(maps.Keys(m.kad))
	return m
}

// satiProbe su sekunde očitanja u punim satima od–do.
func satiProbe(od, do int64, osim ...int64) []int64 {
	var out []int64
	for h := od; h <= do; h++ {
		if !slices.Contains(osim, h) {
			out = append(out, h*3600)
		}
	}
	return out
}

// slaganjeNizova je slaganje s već pročitanim nizovima; susjedi rupe mirni i
// uz-isti bez očitanja su tu i kad ih test ne zada.
func slaganjeNizova(nizovi ...*izmjereno) *slaganje {
	s := &slaganje{izmjereni: map[kljucNiza]*izmjereno{}}
	for _, m := range append([]*izmjereno{nizProbe("mirni", nil), nizProbe("uz-isti", nil)}, nizovi...) {
		s.izmjereni[m.kljuc] = m
	}
	return s
}

// modelProbe zadaje drugu obalu, susjede i prenesene letve probe.
func modelProbe(t *testing.T) {
	t.Helper()
	obale, rek, pren, unatrag := prognoza.ParoviObala, prognoza.Rekonstrukcije, prognoza.PreneseneLetve, prognoza.UnatragLetve
	t.Cleanup(func() {
		prognoza.ParoviObala, prognoza.Rekonstrukcije, prognoza.PreneseneLetve, prognoza.UnatragLetve = obale, rek, pren, unatrag
	})
	prognoza.ParoviObala = [][2]string{{"lijeva", "desna"}, {"susjed", "susjed-preko"}, {"prenesena", "prenesena-preko"},
		{"unatrag", "unatrag-preko"}}
	prognoza.Rekonstrukcije = map[string][]prognoza.Susjed{"rupa": {{Letva: "susjed", Zastoj: 2, Traje: 5},
		{Letva: "nizvodni", Zastoj: -3, Traje: 4}, {Letva: "mirni", Zastoj: 1}, {Letva: "uz-isti", Traje: 2}}}
	prognoza.PreneseneLetve = []struct {
		Letva  string
		Izvori []string
	}{{"prenesena", []string{"izvor-a", "izvor-b"}}}
	prognoza.UnatragLetve = []prognoza.LetvaUnatrag{{Letva: "unatrag", Izvor: "izvor-a", Kasni: 5, Lanac: 10}}
}

const ciljProbe, prviProbe = 1000, 977

// Sat dobiva najbliže očitanje, kao u modelu. Loše očitanje u satu prije
// prozora, bliže prvom satu od dobrog, model uzme za prvi sat; loše
// očitanje 40 minuta iza cilja ide idućem satu i dan 0 ne dira.
func TestDanNulaSatKaoModel(t *testing.T) {
	for ime, s := range map[string]struct {
		dobra []int64
		losa  int64
		zeli  bool
	}{
		"jednako daleko, ranije": {append(satiProbe(prviProbe+1, ciljProbe), prviProbe*3600+10*60), prviProbe*3600 - 10*60, true},
		"dalje od dobrog":        {append(satiProbe(prviProbe+1, ciljProbe), prviProbe*3600+10*60), prviProbe*3600 - 20*60, false},
		"40 minuta iza cilja":    {satiProbe(prviProbe, ciljProbe), ciljProbe*3600 + 40*60, false},
		"pola sata iza cilja":    {satiProbe(prviProbe, ciljProbe-1), ciljProbe*3600 + 30*60, true},
		"pola sata pred prvim":   {satiProbe(prviProbe+1, ciljProbe), prviProbe*3600 - 30*60, true},
		"prije, prvi dobar":      {satiProbe(prviProbe, ciljProbe), (prviProbe-1)*3600 + 20*60, false},
		"uz bliže dobro":         {satiProbe(prviProbe, ciljProbe), 990*3600 + 3*60, false},
		"jedino u satu":          {satiProbe(prviProbe, ciljProbe, 990), 990*3600 + 3*60, true},
	} {
		sl := slaganjeNizova(nizProbe("x", s.dobra, s.losa))
		if got := sl.danNulaUKvaru("x", ciljProbe, ciljProbe); got != s.zeli {
			t.Errorf("%s: %v", ime, got)
		}
	}
}

// Sat druge obale koji letva nema dira redak popisa druge obale do pola sata
// od njega.
func TestDanNulaRedakDrugeObale(t *testing.T) {
	modelProbe(t)
	for kad, zeli := range map[int64]bool{990*3600 - 1801: false, 990*3600 - 1800: true, 990*3600 + 1800: true, 990*3600 + 1801: false} {
		k := time.Unix(kad, 0)
		sl := slaganjeNizova(nizProbe("lijeva", satiProbe(prviProbe, ciljProbe, 990)), nizProbe("desna", satiProbe(prviProbe-20, ciljProbe)))
		sl.poNizu = map[kljucNiza][]arhiva.KvarPrograma{{"desna", "vodostaj"}: {{Od: k, Do: &k}}}
		if got := sl.danNulaUKvaru("lijeva", ciljProbe, ciljProbe); got != zeli {
			t.Errorf("redak druge obale u %d s od sata: %v", kad-990*3600, got)
		}
	}
}

// Redak popisa s vremenom dira dan 0 kad siječe prozor, s pola sata koje
// pravilo sata seže na obje strane.
func TestDanNulaRedakSVremenom(t *testing.T) {
	for kad, zeli := range map[int64]bool{
		prviProbe*3600 - 1801: false, prviProbe*3600 - 1800: true, ciljProbe*3600 + 1800: true, ciljProbe*3600 + 1801: false,
	} {
		k := time.Unix(kad, 0)
		sl := slaganjeNizova(nizProbe("x", satiProbe(prviProbe, ciljProbe)))
		sl.poNizu = map[kljucNiza][]arhiva.KvarPrograma{{"x", "vodostaj"}: {{Od: k, Do: &k}}}
		if got := sl.danNulaUKvaru("x", ciljProbe, ciljProbe); got != zeli {
			t.Errorf("redak u %d s: %v", kad-prviProbe*3600, got)
		}
	}
}

// Model premošćuje rupu do prvog sata u prozoru iz zadnjeg sata prije njega
// samo kad nisu dalje od 12 sati.
func TestDanNulaPremostivanje(t *testing.T) {
	for ime, s := range map[string]struct {
		dobra []int64
		losa  int64
		zeli  bool
	}{
		"premošteno":            {satiProbe(prviProbe+2, ciljProbe), (prviProbe - 3) * 3600, true},
		"sljedeći predaleko":    {satiProbe(prviProbe+10, ciljProbe), (prviProbe - 3) * 3600, false},
		"sljedeći na 12 sati":   {satiProbe(prviProbe+9, ciljProbe), (prviProbe - 3) * 3600, true},
		"dobro između":          {append(satiProbe(prviProbe+2, ciljProbe), (prviProbe-1)*3600), (prviProbe - 3) * 3600, false},
		"prvi sat ima očitanje": {satiProbe(prviProbe, ciljProbe), (prviProbe - 1) * 3600, false},
		"prozor bez očitanja":   {nil, (prviProbe - 1) * 3600, false},
	} {
		sl := slaganjeNizova(nizProbe("x", s.dobra, s.losa))
		if got := sl.danNulaUKvaru("x", ciljProbe, ciljProbe); got != s.zeli {
			t.Errorf("%s: %v", ime, got)
		}
	}
}

// Sat koji letva nema model puni s druge obale, pa ga dira kvar druge
// obale; sat koji letva ima nije s druge obale. Druga obala puni sve sate
// ili nijedan: kad puni prvi sat prozora, ne premošćuje se ništa, a s njom
// premošćivanje može krenuti iz sata koji bez nje ne bi bio dovoljno blizu.
func TestDanNulaDrugaObala(t *testing.T) {
	modelProbe(t)
	for ime, s := range map[string]struct {
		lijeva, desna []int64
		losaL, losaD  int64
		zeli          bool
	}{
		"rupa u prozoru":           {satiProbe(prviProbe, ciljProbe, 990), satiProbe(prviProbe-20, ciljProbe, 990), -1, 990 * 3600, true},
		"vlastiti sat":             {satiProbe(prviProbe, ciljProbe), satiProbe(prviProbe-20, ciljProbe, 990), -1, 990 * 3600, false},
		"obala puni prvi sat":      {satiProbe(prviProbe+2, ciljProbe), satiProbe(prviProbe, prviProbe+1), -1, (prviProbe - 1) * 3600, false},
		"premošteno s obale":       {satiProbe(prviProbe+2, ciljProbe), nil, -1, (prviProbe - 1) * 3600, true},
		"obala bliže od vlastitog": {satiProbe(990, ciljProbe), []int64{(prviProbe + 1) * 3600}, (prviProbe - 11) * 3600, -1, true},
		"bez obale predaleko":      {satiProbe(990, ciljProbe), nil, (prviProbe - 11) * 3600, -1, false},
	} {
		sl := slaganjeNizova(nizProbe("lijeva", s.lijeva, s.losaL), nizProbe("desna", s.desna, s.losaD))
		if got := sl.danNulaUKvaru("lijeva", ciljProbe, ciljProbe); got != s.zeli {
			t.Errorf("%s: %v", ime, got)
		}
	}
}

// Rupu dulju od šest sati, a ne dulju od 48, model puni iz krajeva rupe i
// susjeda u satima pomaknutima za zastoj; rupu iza zadnjeg sata do izdanja
// samo uzvodni susjed, najviše 24 sata. Susjedu sate prije toga dopuni druga
// obala, a sat susjeda poslije izdanja model nije imao. Rupa počinje prije
// prozora, pa joj je prvi kraj izvan njega.
func TestDanNulaRekonstrukcija(t *testing.T) {
	modelProbe(t)
	if rubRekonstrukcije() != prognoza.RekonstrukcijaProsla+1+2 {
		t.Errorf("rub rekonstrukcije %d: cijela rupa i najveći zastoj", rubRekonstrukcije())
	}
	rupaOd, rupaDo := int64(972), int64(979) // osam sati bez očitanja
	letva := satiProbe(prviProbe-30, ciljProbe, satiOdDo(rupaOd, rupaDo)...)
	for ime, s := range map[string]struct {
		rupa, susjed []int64
		losaRupa     []int64
		losaSusjed   int64
		zeli         bool
	}{
		"susjed u rupi":         {letva, nil, nil, (978 - 2) * 3600, true},
		"susjed na kraju rupe":  {letva, nil, nil, (rupaDo + 1 - 2) * 3600, true},
		"susjed izvan rupe":     {letva, nil, nil, 990 * 3600, false},
		"kraj rupe loš":         {letva, nil, []int64{(rupaOd - 1) * 3600}, -1, true},
		"daleki kraj rupe loš":  {satiProbe(prviProbe-30, ciljProbe, satiOdDo(961, 985)...), nil, []int64{960 * 3600}, -1, true},
		"susjed u zadnjem satu": {satiProbe(prviProbe-30, 990), nil, nil, (990 - 2) * 3600, true},
		"rupa od šest sati":     {satiProbe(prviProbe-30, ciljProbe, satiOdDo(974, 979)...), nil, nil, (978 - 2) * 3600, false},
		"rupa iza zadnjeg sata": {satiProbe(prviProbe-30, 990), nil, nil, (995 - 2) * 3600, true},
		"predugo iza zadnjeg":   {satiProbe(prviProbe-30, 970), nil, nil, (995 - 2) * 3600, false},
		"24 sata iza zadnjeg":   {satiProbe(prviProbe-30, 971), nil, nil, (995 - 2) * 3600, true},
		"rupa od 48 sati":       {satiProbe(prviProbe-60, ciljProbe, satiOdDo(951, 998)...), nil, nil, (980 - 2) * 3600, true},
		"rupa od 49 sati":       {satiProbe(prviProbe-60, ciljProbe, satiOdDo(951, 999)...), nil, nil, (980 - 2) * 3600, false},
		"preko druge obale":     {letva, satiProbe(prviProbe-40, ciljProbe, 976), nil, 976 * 3600, true},
		"zadnji sat pred rupom": {satiProbe(prviProbe-30, 975), nil, []int64{975 * 3600}, -1, true},
	} {
		susjed := nizProbe("susjed", satiProbe(prviProbe-40, ciljProbe, s.losaSusjed/3600), s.losaSusjed)
		preko := nizProbe("susjed-preko", nil)
		if s.susjed != nil {
			susjed = nizProbe("susjed", s.susjed)
			preko = nizProbe("susjed-preko", nil, s.losaSusjed)
		}
		sl := slaganjeNizova(nizProbe("rupa", s.rupa, s.losaRupa...), susjed, preko, nizProbe("nizvodni", nil))
		if got := sl.danNulaUKvaru("rupa", ciljProbe, ciljProbe); got != s.zeli {
			t.Errorf("%s: %v", ime, got)
		}
	}
}

// Nizvodni susjed ne puni rupu koja traje, a njegov sat poslije izdanja
// model nije imao; uzvodni susjed sa zastojem 0 puni rupu koja traje, a
// susjed bez trajanja ne puni. Sat letve poslije izdanja model nije imao,
// pa je rupa za njega trajala, a drugi kraj prošle rupe može biti iza
// prozora. Premošćivanje do prozora može krenuti iz sata koji je susjed
// popunio prije prozora.
func TestDanNulaRekonstrukcijaSusjedi(t *testing.T) {
	modelProbe(t)
	traje, kasna := satiProbe(prviProbe-30, 990), satiProbe(prviProbe-30, ciljProbe, satiOdDo(993, 999)...)
	iza := satiProbe(prviProbe-30, 1020, satiOdDo(990, 1010)...)
	nizvodni := func(los int64) *izmjereno { return nizProbe("nizvodni", satiProbe(prviProbe, ciljProbe+5), los*3600) }
	for ime, s := range map[string]struct {
		rupa   *izmjereno
		ostali []*izmjereno
		izdano int64
		zeli   bool
	}{
		"nizvodni u rupi koja traje":  {nizProbe("rupa", traje), []*izmjereno{nizvodni(996)}, ciljProbe, false},
		"nizvodni prije izdanja":      {nizProbe("rupa", kasna), []*izmjereno{nizvodni(ciljProbe + 2)}, 1100, true},
		"nizvodni poslije izdanja":    {nizProbe("rupa", kasna), []*izmjereno{nizvodni(ciljProbe + 2)}, ciljProbe, false},
		"nizvodni u satu izdanja":     {nizProbe("rupa", kasna), []*izmjereno{nizvodni(ciljProbe)}, ciljProbe, true},
		"uzvodni sa zastojem 0":       {nizProbe("rupa", traje), []*izmjereno{nizProbe("uz-isti", satiProbe(prviProbe-40, ciljProbe), 994*3600)}, ciljProbe, true},
		"susjed bez trajanja":         {nizProbe("rupa", traje), []*izmjereno{nizProbe("mirni", satiProbe(prviProbe-40, ciljProbe), 994*3600)}, ciljProbe, false},
		"rupa trajala u satu izdanja": {nizProbe("rupa", iza), []*izmjereno{nizvodni(998)}, ciljProbe, false},
		"drugi kraj prošle rupe":      {nizProbe("rupa", iza, 1011*3600), nil, 1100, true},
		"premošćeno iz popunjenog": {nizProbe("rupa", satiProbe(prviProbe-30, ciljProbe, satiOdDo(972, 979)...)),
			[]*izmjereno{nizProbe("susjed", satiProbe(prviProbe-40, ciljProbe, 975, 976, 977), 972*3600)}, ciljProbe, true},
	} {
		sl := slaganjeNizova(append([]*izmjereno{s.rupa, nizProbe("susjed", nil), nizProbe("susjed-preko", nil), nizProbe("nizvodni", nil)}, s.ostali...)...)
		if got := sl.danNulaUKvaru("rupa", s.izdano, ciljProbe); got != s.zeli {
			t.Errorf("%s: %v", ime, got)
		}
	}
}

func satiOdDo(od, do int64) []int64 {
	var out []int64
	for h := od; h <= do; h++ {
		out = append(out, h)
	}
	return out
}

// Dan 0 prenesene letve je dan 0 izvora uz pomak iz zadnjeg sata letve i
// izvora do izdanja, ne stariji od tri sata. Vlastiti prozor letve ga ne
// dira.
func TestDanNulaPrenesene(t *testing.T) {
	modelProbe(t)
	puni := satiProbe(prviProbe-20, ciljProbe)
	for ime, s := range map[string]struct {
		letva, izvorB []int64
		losaLetve     int64
		losaIzvora    int64
		zeli          bool
	}{
		"izvor u prozoru":      {puni, puni, -1, 990 * 3600, true},
		"izvor u prvom satu":   {puni, puni, -1, prviProbe * 3600, true},
		"letva u prozoru":      {puni, puni, 990 * 3600, -1, false},
		"letva u satu izdanja": {puni, puni, ciljProbe * 3600, -1, true},
		"zadnji sat letve":     {satiProbe(prviProbe, ciljProbe-3), puni, (ciljProbe - 3) * 3600, -1, true},
		"prije zadnjeg sata":   {satiProbe(prviProbe, ciljProbe-1), puni, (ciljProbe - 2) * 3600, -1, false},
		"stariji od tri sata":  {satiProbe(prviProbe, ciljProbe-5), puni, (ciljProbe - 4) * 3600, -1, false},
		"izvor u satu izdanja": {puni, puni, -1, ciljProbe * 3600, true},
		"sat s druge obale":    {satiProbe(prviProbe, ciljProbe-1), puni, -1, -1, true},
	} {
		izvorB := nizProbe("izvor-b", s.izvorB, s.losaIzvora)
		preko := nizProbe("prenesena-preko", nil)
		if ime == "sat s druge obale" {
			preko = nizProbe("prenesena-preko", nil, ciljProbe*3600)
		}
		sl := slaganjeNizova(nizProbe("prenesena", s.letva, s.losaLetve), nizProbe("izvor-a", puni), izvorB, preko)
		if got := sl.danNulaUKvaru("prenesena", ciljProbe, ciljProbe); got != s.zeli {
			t.Errorf("%s: %v", ime, got)
		}
	}
}

// Letvi s prognozom unatrag dan 0 je dan 0 izvora uz pomak iz zadnjeg
// vlastitog sata letve do izdanja, ne starijeg od tri sata. Pomak ne gleda
// drugu obalu, a vlastiti prozor letve dan 0 ne dira.
func TestDanNulaUnatrag(t *testing.T) {
	modelProbe(t)
	puni := satiProbe(prviProbe-20, ciljProbe)
	for ime, s := range map[string]struct {
		letva, izvor          []int64
		losaLetve, losaIzvora int64
		zeli                  bool
	}{
		"izvor u prozoru":      {puni, puni, -1, prviProbe * 3600, true},
		"izvor u satu izdanja": {puni, puni, -1, ciljProbe * 3600, true},
		"letva u prozoru":      {puni, puni, 990 * 3600, -1, false},
		"letva u satu izdanja": {puni, puni, ciljProbe * 3600, -1, true},
		"zadnji sat letve":     {satiProbe(prviProbe, ciljProbe-3), puni, (ciljProbe - 3) * 3600, -1, true},
		"stariji od tri sata":  {satiProbe(prviProbe, ciljProbe-5), puni, (ciljProbe - 4) * 3600, -1, false},
		"sat s druge obale":    {satiProbe(prviProbe, ciljProbe-1), puni, -1, -1, false},
	} {
		sl := slaganjeNizova(nizProbe("unatrag", s.letva, s.losaLetve), nizProbe("izvor-a", s.izvor, s.losaIzvora),
			nizProbe("unatrag-preko", nil, ciljProbe*3600))
		if got := sl.danNulaUKvaru("unatrag", ciljProbe, ciljProbe); got != s.zeli {
			t.Errorf("%s: %v", ime, got)
		}
	}
}

// Greška čitanja niza pamti se, prva, a provjera ide dalje s praznim nizom.
func TestDanNulaGreskaCitanja(t *testing.T) {
	modelProbe(t)
	ctx := context.Background()
	tx, err := novaArhiva(t, punjenje).BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	_ = tx.Rollback() // zatvorena snimka
	sl := slaganjeNizova(nizProbe("lijeva", satiProbe(prviProbe, ciljProbe, 990)))
	sl.ctx, sl.q, sl.izmjerenoOd = ctx, tx, new(int64)
	if sl.danNulaUKvaru("lijeva", ciljProbe, ciljProbe) || sl.greskaMjerenog == nil {
		t.Fatalf("greška čitanja: %v", sl.greskaMjerenog)
	}
	prva := errors.New("prva")
	sl.greskaMjerenog = prva
	if sl.danNulaUKvaru("lijeva", ciljProbe, ciljProbe); sl.greskaMjerenog != prva {
		t.Errorf("prva greška nije ostala: %v", sl.greskaMjerenog)
	}
}

// Greška čitanja niza pri provjeri dana 0 zaustavlja dnevne prognoze.
func TestDnevnaIzdanaGreskaCitanja(t *testing.T) {
	obale := prognoza.ParoviObala
	t.Cleanup(func() { prognoza.ParoviObala = obale })
	prognoza.ParoviObala = [][2]string{{"alfa", "alfa-preko"}}
	ctx := context.Background()
	p, err := noviPisac(t.TempDir(), "proba.csv", "a")
	if err != nil {
		t.Fatal(err)
	}
	tx, err := novaArhiva(t, punjenje).BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	_ = tx.Rollback() // zatvorena snimka
	ptx, err := novePrognoze(t, "").BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	defer ptx.Rollback() // test samo čita
	s := slaganjeNizova(nizProbe("alfa", nil))
	s.ctx, s.q, s.pq, s.satSnimke, s.izmjerenoOd = ctx, tx, ptx, satSnimkeProbe, new(int64)
	if err := s.dnevneIzdane(p); err == nil || !strings.Contains(err.Error(), "izmjereno alfa-preko vodostaj") {
		t.Errorf("greška čitanja druge obale: %v", err)
	}
}

// slaganjeKisomjera je slaganje s kvarovima kišomjera kz-9 označenima iz
// izmišljenih zapisa: satni u 100 h (7 mm), dnevni u 240 h (40 mm) i satni
// pola sata prije 1970. (50 mm) su u kvaru po rasponu vrijednosti, a redak s
// vremenom pokriva 400–410 h.
func slaganjeKisomjera(t *testing.T) *slaganje {
	t.Helper()
	od, do := time.Unix(400*3600, 0), time.Unix(410*3600, 0)
	return slaganjeKisomjeraSRetcima(t, []arhiva.KvarPrograma{{Izvor: "izv", Najmanje: broj64(30)},
		{Izvor: "izv", Najmanje: broj64(6), Najvise: broj64(8)}, {Izvor: "izv", Od: od, Do: &do}})
}

func slaganjeKisomjeraSRetcima(t *testing.T, retci []arhiva.KvarPrograma) *slaganje {
	t.Helper()
	ctx := context.Background()
	tx, err := novaArhiva(t, `INSERT INTO spoj (letva, velicina, korak, vrijeme, vrijednost, izvor, vrsta, tocnost) VALUES
		('kz-9', 'oborina', 'satni', 360000, 7, 'izv', 'zbroj', 50),
		('kz-9', 'oborina', 'satni', 363600, 2, 'izv', 'zbroj', 50),
		('kz-9', 'oborina', 'satni', -1800, 50, 'izv', 'zbroj', 50),
		('kz-9', 'oborina', 'dnevni', 864000, 40, 'izv', 'zbroj', 50),
		('kz-9', 'oborina', 'dnevni', 950400, 3, 'izv', 'zbroj', 50),
		('kz-9', 'vodostaj', 'satni', 0, 99, 'izv', 'trenutna', 50);`).BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tx.Rollback() }) // test samo čita
	s := &slaganje{ctx: ctx, q: tx, satiKvara: map[satNiza]bool{}, kvarniDani: map[danNiza]bool{},
		slivoviKise: map[string][]string{"kisomjer:kz-9": {"kz-9"}},
		poNizu:      map[kljucNiza][]arhiva.KvarPrograma{{"kz-9", "oborina"}: retci}}
	s.u.Tocke = []models.Kisomjer{{Code: "kz-9", Vrsta: models.KisomjerStvarni}}
	if err := s.oznaciKvaroveKise(); err != nil {
		t.Fatal(err)
	}
	return s
}

// Kvar kišomjera pogađa sat satnog zapisa i sve sate na koje je razdijeljen
// dnevni zbroj, od 12 sati prije do 36 sati poslije ponoći dana.
func TestKisomjerUKvaru(t *testing.T) {
	s := slaganjeKisomjera(t)
	for h, zeli := range map[int64]bool{100: true, 101: false, -1: true, 0: false, 227: false, 228: true, 276: true, 277: false} {
		if s.satiKvara[satNiza{"kz-9", "oborina", h}] != zeli {
			t.Errorf("sat %d u kvaru: %v", h, !zeli)
		}
	}
}

// Dnevni zbroj je kiša cijelog razdoblja, pa ga dira i redak popisa svog
// izvora koji siječe samo koji sat razdoblja, a ne trenutak zapisa. Zbroj
// dana s ponoći u 240. satu pokriva kišu od 227. do 276. sata.
func TestDnevniKisomjeraURazdoblju(t *testing.T) {
	trenutak := func(s int64) *time.Time { u := time.Unix(s, 0); return &u }
	for ime, s := range map[string]struct {
		izvor string
		od    int64
		zeli  bool
	}{
		"prvi sat razdoblja":   {"izv", 227*3600 + 1, true},
		"prije razdoblja":      {"izv", 227 * 3600, false},
		"zadnji sat razdoblja": {"izv", 276 * 3600, true},
		"poslije razdoblja":    {"izv", 276*3600 + 1, false},
		"drugi izvor":          {"drugi", 250 * 3600, false},
	} {
		sl := slaganjeKisomjeraSRetcima(t, []arhiva.KvarPrograma{{Izvor: s.izvor, Od: *trenutak(s.od), Do: trenutak(s.od)}})
		if got := sl.satiKvara[satNiza{"kz-9", "oborina", 250}]; got != s.zeli {
			t.Errorf("%s: %v", ime, got)
		}
	}
}

// Dan kiše izdanja gleda sate kišomjera u kvaru i retke s vremenom, u 24
// sata do sata kraja dana, s njim; dan −1 su 24 sata prije dana 0.
// Prognozirana kiša ostaje i uz kvar.
func TestKisaIzdanjaKisomjera(t *testing.T) {
	s := slaganjeKisomjera(t)
	for izdano, dani := range map[int64][2]bool{250: {true, false}, 228: {true, false}, 226: {false, false}, 299: {true, true}, 300: {false, true},
		400: {true, false}, 434: {false, true}, 458: {false, false}} {
		if got := [2]bool{s.kisaUKvaru("kisomjer:kz-9", izdano, 0), s.kisaUKvaru("kisomjer:kz-9", izdano, -1)}; got != dani {
			t.Errorf("izdanje %d: dan 0 i −1 u kvaru %v", izdano, got)
		}
		if s.kisaUKvaru("kisomjer:kz-9", izdano, 1) {
			t.Errorf("izdanje %d: prognozirana kiša u kvaru", izdano)
		}
	}
}

// Kvar kiše koji se ne da pročitati zaustavlja kišu izdanja.
func TestKisaIzdanjaZatvorenaSnimka(t *testing.T) {
	s := slaganjeKisomjera(t)
	_ = s.q.Rollback() // zatvorena snimka
	s.slivoviKise["A"] = []string{"k-1"}
	s.poNizu[kljucNiza{"k-1", "oborina"}] = []arhiva.KvarPrograma{{Izvor: "izv"}}
	if err := s.kisaIzdanja(nil); err == nil || !strings.Contains(err.Error(), "kvar kiše k-1") {
		t.Errorf("zatvorena snimka: %v", err)
	}
}

// Očitanje u kvaru izostavlja sate kojima ga pravilo sata modela smije dati:
// očitanje pola sata iza punog sata ide i satu prije.
func TestIzostaviSatPoPraviluModela(t *testing.T) {
	for kad, zeli := range map[int64][]int64{100*3600 + 1799: {100}, 100*3600 + 1800: {100, 101}, 100*3600 + 1801: {101}} {
		s := &slaganje{kvarniDani: map[danNiza]bool{}, satiKvara: map[satNiza]bool{}}
		s.izostaviSat("t", "oborina", kad)
		var got []int64
		for k := range s.satiKvara {
			got = append(got, k.sat)
		}
		if slices.Sort(got); !slices.Equal(got, zeli) {
			t.Errorf("očitanje u %d s: sati %v, želim %v", kad-100*3600, got, zeli)
		}
	}
}
