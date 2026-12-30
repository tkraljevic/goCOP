package web

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/obracun"
	"gocop/internal/repository"
	"gocop/internal/service"
	"gocop/internal/xlsxw"
)

// tablicaP je mala tablica s dvije izmišljene letve na Velikoj i jednom na
// Maloj, za zadano razdoblje. vodostaj daje jutro po stupcu i danu.
func tablicaP(r razdobljeJutra, vodostaj func(stupac, dan int) jutroDana) tablicaJutra {
	prag := func(cm int) models.Threshold { return models.Threshold{Cm: &cm} }
	t := tablicaJutra{Podnaslov: "BP 7 Mali sliv", Razdoblje: r, Neradni: func(d time.Time) bool {
		return d.Weekday() == time.Saturday || d.Weekday() == time.Sunday || obracun.Hrvatski{}.Blagdan(d)
	}}
	for i, l := range []letvaJutra{
		{Voda: "Mala", SifraVode: "v-mala", Dionice: []string{"P.1.3"}, Letva: models.Station{Name: "Mali Most", KotaNM: true}},
		{Voda: "Velika", SifraVode: "v-velika", Dionice: []string{"P.1.1", "P.1.2"}, Letva: models.Station{Name: "Gornji Primjerski Brod",
			Stationing: "rkm 120,5", ZeroDatum: fp(81.234), Prep: prag(200), Regular: prag(300), Emergency: prag(400), State: prag(500),
		}},
		{Voda: "Velika", SifraVode: "v-velika", Dionice: []string{"P.1.1"}, Letva: models.Station{Name: "Luka (Mađarska)", Stationing: "nkm 3,2",
			ZeroDatumNew: fp(79.5), Regular: models.Threshold{Raw: "po procjeni"}}},
	} {
		s := stupacJutra{letvaJutra: l}
		if i == 1 {
			s.zabiljezeno = zabiljezeno{Najvisi: cmPtr(620), Najnizi: cmPtr(-75)}
		}
		for d := range r.Dani {
			s.Jutra = append(s.Jutra, vodostaj(i, d))
		}
		t.Stupci = append(t.Stupci, s)
	}
	return t
}

// celijeRetka su ćelije prvog retka lista koji počinje zadanim tekstom.
func celijeRetka(t *testing.T, l *xlsxw.List, naziv string) []xlsxw.Celija {
	t.Helper()
	for _, r := range l.Redci {
		if len(r) > 0 && r[0].Tekst == naziv {
			return r
		}
	}
	t.Fatalf("na listu %s nema retka „%s”", l.Naziv, naziv)
	return nil
}

func tekstLista(l *xlsxw.List) string {
	var b strings.Builder
	for _, r := range l.Redci {
		for _, c := range r {
			b.WriteString(c.Tekst + "|")
		}
		b.WriteString("\n")
	}
	return b.String()
}

func TestListMjesecaJutara(t *testing.T) {
	r, err := razdobljeIz("2026-01", danP(3, 1))
	if err != nil {
		t.Fatal(err)
	}
	cm := []float64{150, 200, 300, 400, 500, 160, 170, 180}
	tab := tablicaP(r, func(stupac, dan int) jutroDana {
		if stupac == 1 && (dan == 9 || dan == 10) {
			return jutroDana{Izuzeto: true}
		}
		if stupac != 1 || dan >= len(cm) {
			return jutroDana{}
		}
		j := jutroDana{Ima: true, Cm: cm[dan], Kad: uDanu(r.Dani[dan], 7, 0)}
		if dan == 1 || dan == 2 || dan == 4 {
			j.Zamjena, j.Kad = true, uDanu(r.Dani[dan], 8, 0)
		}
		if dan == 5 || dan == 7 {
			j.BezSata, j.Kad = true, time.Time{}
		}
		return j
	})
	k := knjigaJutara(tab, ZaglavljeIzvoza{Organizacija: "Hrvatske vode"})
	if len(k.Listovi) != 1 || k.Listovi[0].Naziv != "Siječanj 2026." {
		t.Fatalf("listova %d, prvi %q", len(k.Listovi), k.Listovi[0].Naziv)
	}
	l := k.Listovi[0]
	if !l.Vodoravno || !l.NaStranicu {
		t.Error("mjesec mora stati na jednu položenu stranicu")
	}
	if r := l.Zamrzni[0]; l.Zamrzni[1] != 1 || r == 0 || l.Redci[r-1][0].Tekst != "Letva" {
		t.Errorf("zamrznuto %v; pri listanju moraju ostati imena letava i dani", l.Zamrzni)
	}
	// 1. 1. je blagdan, 2. 1. petak, 3. 1. subota
	for dan, zeli := range map[string]struct{ vodostaj, prazno int }{
		"čet 1. 1.": {xlsxw.TablicaSredinaSjena, xlsxw.TablicaSredinaSjena},
		"pet 2. 1.": {xlsxw.StadijPripremno, xlsxw.TablicaSredina},
		"sub 3. 1.": {xlsxw.StadijRedovno, xlsxw.TablicaSredinaSjena},
		"ned 4. 1.": {xlsxw.StadijIzvanredno, xlsxw.TablicaSredinaSjena},
		"pon 5. 1.": {xlsxw.StadijIzvanrednoStanje, xlsxw.TablicaSredina},
	} {
		red := celijeRetka(t, l, dan)
		if !red[2].JeBroj || red[2].Stil != zeli.vodostaj || red[1].JeBroj || red[1].Tekst != "" || red[1].Stil != zeli.prazno {
			t.Errorf("%s: %+v", dan, red)
		}
	}
	for naziv, zeli := range map[string]float64{"Najviši": 500, "Najniži": 150, "Srednjak": 258, "Kota nule (m, Trst)": 81.234, "rkm": 120.5,
		"Najviši zabilježeni": 620, "Najniži zabilježeni": -75, "P.S.": 200, "R.O.": 300, "I.O.": 400, "I.S.": 500} {
		red := celijeRetka(t, l, naziv)
		if !red[2].JeBroj || red[2].Broj != zeli {
			t.Errorf("%s: %+v, želim %g", naziv, red[2], zeli)
		}
		if red[1].JeBroj || red[1].Tekst != "" {
			t.Errorf("%s: letva koja to nema ima %+v, želim prazno", naziv, red[1])
		}
	}
	if red := celijeRetka(t, l, "rkm"); red[3].JeBroj {
		t.Errorf("km nasipa upisan je kao km rijeke: %+v", red[3])
	}
	if red := celijeRetka(t, l, "Dionice"); red[2].Tekst != "P.1.1–2" || red[3].Tekst != "P.1.1" {
		t.Errorf("dionice %+v", red)
	}
	if red := celijeRetka(t, l, "Letva"); red[3].Tekst != "Luka" {
		t.Errorf("ime letve %+v", red[3])
	}
	tekst := tekstLista(l)
	for _, zeli := range []string{
		"Oko 7 h nije bilo očitanja, pa je upisano najbliže između 5 i 10 h: Gornji Primjerski Brod 2.–3. 1. u 08:00, 5. 1. u 08:00.",
		"Upisan je jutarnji vodostaj iz arhive kojem sat očitanja nije zapisan: Gornji Primjerski Brod 6. 1., 8. 1.",
		"Polje je prazno jer je mjerni uređaj bio u kvaru ili vodostaj nije pouzdan: Gornji Primjerski Brod 10.–11. 1.|",
		"Kota nule nije u sustavu Trst: Luka (HVRS71).",
		"Prag nije upisan u cm, pa se po njemu ne boja: Luka R.O. „po procjeni”.",
		"Vrijednosti su kota u cm n. m., a ne vodostaj: Mali Most.",
	} {
		if !strings.Contains(tekst, zeli) {
			t.Errorf("nema „%s” u:\n%s", zeli, tekst)
		}
	}
}

func TestKnjigaGodineJutara(t *testing.T) {
	r, err := razdobljeIz("godina", danP(3, 10))
	if err != nil {
		t.Fatal(err)
	}
	// Gornji Brod nema nijedno jutro u veljači; prvi stupac nikad
	tab := tablicaP(r, func(stupac, dan int) jutroDana {
		m := r.Dani[dan].Month()
		if stupac == 0 || m == time.February {
			return jutroDana{}
		}
		return jutroDana{Ima: true, Cm: float64(100*int(m) + dan%2), Kad: uDanu(r.Dani[dan], 7, 0)}
	})
	k := knjigaJutara(tab, ZaglavljeIzvoza{})
	var nazivi []string
	for _, l := range k.Listovi {
		nazivi = append(nazivi, l.Naziv)
	}
	if strings.Join(nazivi, "|") != "Siječanj 2026.|Veljača 2026.|Ožujak 2026.|Godina 2026." {
		t.Fatalf("listovi %v", nazivi)
	}
	god := k.Listovi[3]
	if !strings.Contains(tekstLista(god), napomenaGodineJutara) {
		t.Error("na godišnjem listu ne piše da je voda tijekom dana mogla biti viša")
	}
	blok := -1
	for _, red := range god.Redci {
		if len(red) < 4 {
			continue
		}
		for i, m := range mjereRedom {
			if red[0].Tekst == m.Blok {
				blok = i
			}
		}
		switch red[0].Tekst {
		case "Siječanj":
			// 31 dan od parnog: najviši 101, najniži 100, srednjak 100,48
			if zeli := []float64{101, 100, 100}[blok]; red[2].Broj != zeli || !red[2].JeBroj {
				t.Errorf("siječanj, blok %d: %+v, želim %g", blok, red[2], zeli)
			}
		case "Ožujak":
			boja := red[2].Stil == xlsxw.StadijRedovno
			if boja != (blok < 2) {
				t.Errorf("ožujak, blok %d: stil %d; srednjak nema boju praga", blok, red[2].Stil)
			}
		case "Veljača", "Travanj", "Prosinac":
			if red[2].JeBroj || red[2].Tekst != "" {
				t.Errorf("%s, blok %d: %+v, želim prazno", red[0].Tekst, blok, red[2])
			}
		case "Do danas":
			if red[1].JeBroj || red[2].Broj != []float64{301, 100, 149}[blok] {
				t.Errorf("do danas, blok %d: %+v", blok, red)
			}
		}
	}
	if blok != 2 {
		t.Errorf("blokova %d, želim 3", blok+1)
	}
}

// Letva bez kote nule koja je prije vodila centimetre, a sad vodi kotu: svi
// dani ostaju, a ni jedna mjera ne miješa jedno i drugo. Zabilježeni su iz iste
// vrste kao zadnji vodostaj, a ispod tablice piše do kada su bili centimetri.
func TestJutraPrijeUCmPoslijeKota(t *testing.T) {
	r, err := razdobljeIz(razdobljeGodina, danP(2, 6))
	if err != nil {
		t.Fatal(err)
	}
	st := models.Station{ID: uuid.New(), Code: "p-jezerce", Name: "Jezerce", AkumulacijaRetencija: true, Record: models.Threshold{Cm: cmPtr(21790)}, Extremes: []models.StationExtreme{
		{Kind: models.ExtremeMax, LevelCm: cmPtr(240)}, {Kind: models.ExtremeMin, LevelCm: cmPtr(15)}, {Kind: models.ExtremeMax, LevelCm: cmPtr(21800)}}}
	slozi := func(cm map[time.Time]int) (*xlsxw.Knjiga, string) {
		var rs []models.Reading
		for dan, v := range cm {
			rs = append(rs, ocitanjeP(uDanu(dan, 7, 0), v, models.ReadingSourceManual))
		}
		tab := tablicaJutra{Razdoblje: r, Neradni: func(time.Time) bool { return false }, Stupci: []stupacJutra{{letvaJutra: letvaJutra{Letva: st}}}}
		procitajJutra(t.Context(), izvoriJutra{ocitanja: popisOcitanja(rs...)}, &tab)
		k := knjigaJutara(tab, ZaglavljeIzvoza{})
		return k, tekstLista(k.Listovi[0])
	}
	k, _ := slozi(map[time.Time]int{danP(1, 30): 120, danP(2, 3): 130, danP(2, 4): 21638, danP(2, 6): 21641})
	sij, velj, god := k.Listovi[0], k.Listovi[1], k.Listovi[2]
	for _, x := range []struct {
		l     *xlsxw.List
		redak string
		zeli  float64
	}{
		{velj, "uto 3. 2.", 130}, {velj, "sri 4. 2.", 21638},
		{velj, "Najviši", 21641}, {velj, "Najniži", 21638}, {velj, "Srednjak", 21640},
		{sij, "Najviši", 120}, {sij, "Najniži", 120}, {sij, "Srednjak", 120},
		{god, "Do danas", 21641}, {god, "Siječanj", 120},
		{velj, "Najviši zabilježeni", 21800}, {velj, "Najniži zabilježeni", 21638}, {sij, "Najniži zabilježeni", 21638},
	} {
		if c := celijeRetka(t, x.l, x.redak)[1]; !c.JeBroj || c.Broj != x.zeli {
			t.Errorf("%s, %s: %+v, a treba %g", x.l.Naziv, x.redak, c, x.zeli)
		}
	}
	const prijelaz = "Jezerce: do 3. 2. upisivani su centimetri na letvi, a od 4. 2. kota vode u cm. Najviši, najniži i srednjak računaju se samo iz onoga u čemu je zadnji vodostaj."
	for _, l := range k.Listovi {
		if s := tekstLista(l); !strings.Contains(s, prijelaz) || strings.Contains(s, "pa je vodostaj kota vode u cm") {
			t.Errorf("%s: %s", l.Naziv, s)
		}
	}

	for opis, x := range map[string]struct {
		cm         map[time.Time]int
		ima, nema  string
		najvisi    float64
		zabiljezen float64
	}{
		"samo kota":  {map[time.Time]int{danP(1, 5): 21638}, "Letva nema kotu nule, pa je vodostaj kota vode u cm: Jezerce.", "centimetri", 21638, 21800},
		"samo cm":    {map[time.Time]int{danP(1, 5): 120}, "", "kota vode", 120, 240},
		"kota pa cm": {map[time.Time]int{danP(1, 5): 21638, danP(1, 8): 120}, "Jezerce: do 5. 1. upisivana je kota vode u cm, a od 8. 1. centimetri na letvi.", "nema kotu nule", 120, 240},
		"izmjenjuju se": {map[time.Time]int{danP(1, 5): 21638, danP(1, 8): 120, danP(1, 9): 21630}, "Jezerce: neki su dani centimetri na letvi, a neki kota vode u cm (brojevi od 5000 naviše).",
			"nema kotu nule", 21638, 21800},
	} {
		k, tekst := slozi(x.cm)
		if !strings.Contains(tekst, x.ima) || strings.Contains(tekst, x.nema) {
			t.Errorf("%s: %s", opis, tekst)
		}
		if a, b := celijeRetka(t, k.Listovi[0], "Najviši")[1].Broj, celijeRetka(t, k.Listovi[0], "Najviši zabilježeni")[1].Broj; a != x.najvisi || b != x.zabiljezen {
			t.Errorf("%s: najviši %g, zabilježeni %g; treba %g i %g", opis, a, b, x.najvisi, x.zabiljezen)
		}
	}
}

// Na Novu godinu knjiga „godine do danas” ima samo siječanj i godišnji list,
// a knjiga prošle godine svih dvanaest mjeseci, svaki sa svojim danima.
func TestKnjigaNaNovuGodinu(t *testing.T) {
	sada := time.Date(2027, 1, 1, 9, 0, 0, 0, models.Zagreb)
	for _, x := range []struct {
		polje, listovi, prviDan, zadnjiDan, ukupno string
	}{
		{"godina", "Siječanj 2027.|Godina 2027.", "pet 1. 1.", "pet 1. 1.", "Do danas"},
		{"2026", "Siječanj 2026.|Veljača 2026.|Ožujak 2026.|Travanj 2026.|Svibanj 2026.|Lipanj 2026.|Srpanj 2026.|Kolovoz 2026.|" +
			"Rujan 2026.|Listopad 2026.|Studeni 2026.|Prosinac 2026.|Godina 2026.", "čet 1. 1.", "čet 31. 12.", "Cijela godina"},
	} {
		r, err := razdobljeIz(x.polje, sada)
		if err != nil {
			t.Fatal(err)
		}
		// prva letva nema nijedno jutro, ostale imaju 150 cm, a zadnji dan 160
		k := knjigaJutara(tablicaP(r, func(stupac, dan int) jutroDana {
			j := jutroDana{Ima: stupac > 0, Cm: 150, Kad: uDanu(r.Dani[dan], 7, 0)}
			if dan == len(r.Dani)-1 {
				j.Cm = 160
			}
			return j
		}), ZaglavljeIzvoza{})
		var nazivi []string
		for _, l := range k.Listovi {
			nazivi = append(nazivi, l.Naziv)
		}
		if got := strings.Join(nazivi, "|"); got != x.listovi {
			t.Fatalf("%s: listovi %s", x.polje, got)
		}
		n := len(k.Listovi)
		celijeRetka(t, k.Listovi[0], x.prviDan)
		if red := celijeRetka(t, k.Listovi[n-2], x.zadnjiDan); red[1].JeBroj || red[2].Broj != 160 {
			t.Errorf("%s: zadnji dan %+v", x.polje, red)
		}
		if red := celijeRetka(t, k.Listovi[n-1], x.ukupno); red[1].JeBroj || red[2].Broj != 160 {
			t.Errorf("%s: redak „%s” %+v", x.polje, x.ukupno, red)
		}
	}
}

func TestRasponJutara(t *testing.T) {
	for _, x := range []struct {
		od, do time.Time
		zeli   string
	}{
		{danP(2, 3), danP(2, 3), "3. 2."},
		{danP(2, 3), danP(2, 9), "3.–9. 2."},
		{danP(1, 28), danP(2, 3), "28. 1. – 3. 2."},
	} {
		if got := rasponJutara(x.od, x.do); got != x.zeli {
			t.Errorf("%q, želim %q", got, x.zeli)
		}
	}
}

// Kad je zamjena puno ili je letva očitana u razno doba dana, uz letvu piše samo
// raspon sati i broj dana.
func TestSatiUNapomeni(t *testing.T) {
	r := mjesecP(t)
	tab := tablicaP(r, func(stupac, dan int) jutroDana {
		j := jutroDana{Ima: true, Cm: 100, Kad: uDanu(r.Dani[dan], 8, 5*(dan%2))}
		switch stupac {
		case 0: // šest zamjena u različite sate
			j.Zamjena = dan < 6
		case 1:
			j.Rucno, j.Kad = dan%2 == 0, uDanu(r.Dani[dan], 8+dan%7, 10)
		case 2:
			j.Rucno, j.Kad = dan == 4, uDanu(r.Dani[dan], 14, 0)
		}
		return j
	})
	got := zamjeneJutara(tab.Stupci, r.Dani, 0, len(r.Dani))
	ime := func(i int) string { return tab.Stupci[i].imeUNapomeni() }
	zeli := []string{"Oko 7 h nije bilo očitanja, pa je upisano najbliže između 5 i 10 h: " + ime(0) + " 8–9 h (6 dana).",
		"Ručno očitano u drugo doba dana: " + ime(1) + " 8–15 h (16 dana); " + ime(2) + " 14 h (1 dan)."}
	if !slices.Equal(got, zeli) {
		t.Errorf("napomene %q, želim %q", got, zeli)
	}
}

// U stupac jedine letve na vodi stane i ime vode; kad je letava više, ime je
// spojeno preko njih i stupac ne širi.
func TestSirinaStupcaPremaVodi(t *testing.T) {
	letva := func(voda string) stupacJutra {
		return stupacJutra{letvaJutra: letvaJutra{Voda: voda, Letva: models.Station{Name: "Luka"}}}
	}
	tab := tablicaJutra{Stupci: []stupacJutra{letva("Primjerskobrodski"), letva("Zamišljenopoljski"), letva("Zamišljenopoljski"), letva("Bara")}}
	if got := tab.sirinaStupca(0); got < 17 {
		t.Errorf("ime vode ne stane u stupac širine %g", got)
	}
	for i := 1; i < len(tab.Stupci); i++ {
		if got := tab.sirinaStupca(i); got != najuzaLetva {
			t.Errorf("stupac %d (%s): širina %g, želim %g", i, tab.Stupci[i].Voda, got, najuzaLetva)
		}
	}
}

// imenaStupaca su imena letava iz zaglavlja lista.
func imenaStupaca(t *testing.T, l *xlsxw.List) string {
	t.Helper()
	var imena []string
	for _, c := range celijeRetka(t, l, "Letva")[1:] {
		imena = append(imena, c.Tekst)
	}
	return strings.Join(imena, "|")
}

// Letva bez ijednog jutra u cijeloj godini nema stupac ni na jednom listu, a
// ona s jednim jutrom ima ga na svima. Ispod tablice svaka izostavljena piše
// jednom, a kad je razlog kvar, uz njega.
func TestIzostaviPrazne(t *testing.T) {
	r, err := razdobljeIz("godina", danP(3, 10))
	if err != nil {
		t.Fatal(err)
	}
	tab := tablicaP(r, func(stupac, dan int) jutroDana {
		switch {
		case stupac == 1 && dan == 40: // 10. 2.
			return jutroDana{Ima: true, Cm: 150, Kad: uDanu(r.Dani[dan], 7, 0)}
		case stupac == 2 && (dan == 9 || dan == 10):
			return jutroDana{Izuzeto: true}
		}
		return jutroDana{}
	})
	if err := tab.izostaviPrazne(true); err != nil {
		t.Fatal(err)
	}
	k := knjigaJutara(tab, ZaglavljeIzvoza{})
	if len(k.Listovi) != 4 {
		t.Fatalf("listova %d", len(k.Listovi))
	}
	for _, l := range k.Listovi {
		if got := imenaStupaca(t, l); got != "Gornji Primjerski Brod" {
			t.Errorf("%s: stupci %s", l.Naziv, got)
		}
		tekst := tekstLista(l)
		for _, zeli := range []string{
			"Bez jutarnjeg vodostaja u 2026. godini: Mali Most.|",
			"Bez jutarnjeg vodostaja u 2026. godini, jer je mjerni uređaj bio u kvaru ili vodostaj nije pouzdan: Luka 10.–11. 1.|",
		} {
			if !strings.Contains(tekst, zeli) {
				t.Errorf("%s: nema „%s” u:\n%s", l.Naziv, zeli, tekst)
			}
		}
		if strings.Count(tekst, "Mali Most") != 1 || strings.Count(tekst, "Luka") != 1 {
			t.Errorf("%s: izostavljena letva mora pisati jednom:\n%s", l.Naziv, tekst)
		}
	}
}

// Za letvu čiji se vodostaji nisu dali pročitati ili provjeriti ne zna se da
// ih nema, pa zadržava stupac i svoju napomenu.
func TestIzostaviPrazneNeZnaSe(t *testing.T) {
	r, err := razdobljeIz("2026-01", danP(3, 1))
	if err != nil {
		t.Fatal(err)
	}
	tab := tablicaP(r, func(int, int) jutroDana { return jutroDana{} })
	tab.Stupci[0].Rupe.Citanje, tab.Stupci[1].Rupe.Kvar = true, true
	if err := tab.izostaviPrazne(true); err != nil {
		t.Fatal(err)
	}
	l := knjigaJutara(tab, ZaglavljeIzvoza{}).Listovi[0]
	if got := imenaStupaca(t, l); got != "Mali Most|Gornji Primjerski Brod" {
		t.Errorf("stupci %s", got)
	}
	if tekst := tekstLista(l); !strings.Contains(tekst, "Bez jutarnjeg vodostaja u ovom razdoblju: Luka.|") || !strings.Contains(tekst, "nije se dao pročitati (Mali Most)") {
		t.Errorf("napomene:\n%s", tekst)
	}
}

// Dvije letve istog imena ispod tablice razlikuje voda.
func TestDvojniciUNapomeni(t *testing.T) {
	r, err := razdobljeIz("2026-01", danP(3, 1))
	if err != nil {
		t.Fatal(err)
	}
	tab := tablicaP(r, func(stupac, dan int) jutroDana {
		return jutroDana{Ima: stupac == 2, Cm: 150, Kad: uDanu(r.Dani[dan], 7, 0)}
	})
	tab.Stupci[1].Letva.Name = "Mali Most"
	oznaciDvojnike(tab.Stupci)
	if err := tab.izostaviPrazne(true); err != nil {
		t.Fatal(err)
	}
	if tekst := tekstLista(knjigaJutara(tab, ZaglavljeIzvoza{}).Listovi[0]); !strings.Contains(tekst, "Bez jutarnjeg vodostaja u ovom razdoblju: Mali Most (Mala), Mali Most (Velika).|") ||
		!strings.Contains(tekst, "Trst: Luka (") {
		t.Errorf("napomene:\n%s", tekst)
	}
}

// Kad nijedna letva nema jutro, tablice nema, a rečenica kaže zašto.
func TestIzostaviPrazneSve(t *testing.T) {
	r, err := razdobljeIz("2026-01", danP(3, 1))
	if err != nil {
		t.Fatal(err)
	}
	const nema = "u tom razdoblju nijedna od odabranih letava nema jutarnji vodostaj"
	for _, x := range []struct {
		kvar, arhiva bool
		zeli         string
	}{
		{false, true, nema},
		{false, false, nema + ", a arhiva vodostaja na ovom računalu nije otvorena"},
		{true, true, nema + ". Mjerni uređaj bio je u kvaru ili vodostaj nije pouzdan: Mali Most, Gornji Primjerski Brod, Luka"},
	} {
		tab := tablicaP(r, func(int, int) jutroDana { return jutroDana{Izuzeto: x.kvar} })
		if err := tab.izostaviPrazne(x.arhiva); err == nil || err.Error() != x.zeli {
			t.Errorf("%v, želim %s", err, x.zeli)
		}
	}
}

// okolinaJutara je rukovatelj letava nad probnom bazom: sektor P s
// područjima 1 (dvije letve na dionicama) i 2 (dionica bez letve).
type okolinaJutara struct {
	h     *StationsHandler
	baza  *sql.DB
	rs    *repository.ReadingRepository
	brod  *models.Station
	danas time.Time
}

func novaOkolinaJutara(t *testing.T) *okolinaJutara {
	t.Helper()
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "jutra.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { baza.Close() })
	for _, q := range []string{
		`INSERT INTO sectors (id, name, vgo_name, center_cop) VALUES ('P', 'Sektor P', 'VGO Primjerovo', 'COP Primjerovo')`,
		`INSERT INTO areas (id, sector_id, name, vgi_name, subcenter) VALUES (1, 'P', 'Prvi sliv', 'VGI Prvi', ''), (2, 'P', 'Drugi sliv', 'VGI Drugi', '')`,
		`INSERT INTO sections (code, area_id, sector_id, description, created_at, updated_at) VALUES
			('P.1.1', 1, 'P', 'prva', '2026-01-01 00:00:00', '2026-01-01 00:00:00'),
			('P.2.1', 2, 'P', 'druga', '2026-01-01 00:00:00', '2026-01-01 00:00:00')`,
	} {
		if _, err := baza.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	rec, ctx := ledger.New(baza, "test"), context.Background()
	postaje := repository.NewStationRepository(baza, rec)
	o := &okolinaJutara{baza: baza, rs: repository.NewReadingRepository(baza, rec), danas: naSat(time.Now().In(models.Zagreb), 0),
		brod: &models.Station{ID: uuid.New(), Code: "p-brod", Name: "Primjerski Brod", Watercourse: "Velika", Prep: models.Threshold{Cm: cmPtr(200)}}}
	for i, st := range []*models.Station{o.brod, {ID: uuid.New(), Code: "p-luka", Name: "Primjerska Luka", Watercourse: "Velika"},
		{ID: uuid.New(), Code: "batina", Name: "Batina", Watercourse: "Dunav"}} {
		if err := postaje.CreateStation(ctx, st); err != nil {
			t.Fatal(err)
		}
		if i < 2 {
			if _, err := baza.Exec(`INSERT INTO section_stations (id, section_code, station_id, created_at) VALUES (?, 'P.1.1', ?, '2026-01-01 00:00:00')`,
				st.Code, st.ID.String()); err != nil {
				t.Fatal(err)
			}
		}
	}
	rd := ocitanjeP(uDanu(o.danas.AddDate(0, 0, -1), 7, 0).UTC(), 217, models.ReadingSourceManual)
	rd.StationID = o.brod.ID.String()
	if err := o.rs.Create(ctx, &rd); err != nil {
		t.Fatal(err)
	}
	dionice := service.NewSectionService(repository.NewSectionRepository(baza, rec), service.NewSSEBroker())
	o.h = NewStationsHandler(service.NewStationService(postaje, dionice, service.NewSSEBroker()), nil)
	o.h.SetPageTemplates(nil, nil, nil, nil, dionice, service.NewWatercourseService(repository.NewWatercourseRepository(baza, rec)))
	o.h.SetReadingService(service.NewReadingService(o.rs, postaje, nil, nil, nil))
	o.h.SetUstroj(func() ([]models.Sector, []models.Area) {
		return []models.Sector{{ID: "P", Name: "Sektor P"}}, []models.Area{{ID: 1, SectorID: "P", Name: "Prvi sliv"}, {ID: 2, SectorID: "P", Name: "Drugi sliv"}}
	})
	o.h.SetSektor(func(_ context.Context, id string) *models.Sector {
		return &models.Sector{ID: id, VgoName: "VGO Primjerovo", CenterCop: "COP Primjerovo"}
	})
	return o
}

func (o *okolinaJutara) trazi(podrucje, tablica, razdoblje string) *httptest.ResponseRecorder {
	q := url.Values{"podrucje": {podrucje}, "tablica": {tablica}, "razdoblje": {razdoblje}}
	w := httptest.NewRecorder()
	o.h.JutarnjiXLSX(w, httptest.NewRequest(http.MethodGet, "/stations/jutarnji.xlsx?"+q.Encode(), nil))
	return w
}

func TestJutarnjiXLSX(t *testing.T) {
	o := novaOkolinaJutara(t)
	arh := arhivaJutara(t, satniZapis{"p-luka", uDanu(o.danas.AddDate(0, 0, -20), 7, 0), 88, "p"})
	o.h.SetArhiva(func() *repository.ArhivaRepository { return arh })
	w := o.trazi("1", tablicaMjerodavne, razdoblje30Dana)
	if w.Code != http.StatusOK {
		t.Fatalf("odgovor %d: %s", w.Code, w.Header().Get("Location"))
	}
	if ime := w.Header().Get("Content-Disposition"); !strings.Contains(ime, `"jutarnji-vodostaji-bp-1-30-dana-do-`+o.danas.Format("2006-01-02")+`.xlsx"`) {
		t.Errorf("ime datoteke %s", ime)
	}
	x := xlsxTekst(t, w.Body.Bytes())
	for _, zeli := range []string{"VGO Primjerovo", "Jutarnji vodostaji · Zadnjih 30 dana", "Mjerodavne letve, BP 1 Prvi sliv", "Primjerski Brod", "Primjerska Luka", "<v>217</v>", "<v>88</v>"} {
		if !strings.Contains(x, zeli) {
			t.Errorf("u datoteci nema „%s”", zeli)
		}
	}
	if strings.Contains(x, "Arhiva vodostaja") || strings.Contains(x, "Batina") || strings.Contains(x, "samo su iz registra") {
		t.Error("napomena o arhivi koja je otvorena ili letva izvan područja")
	}
	if n := strings.Count(x, "<v>217</v>"); n != 6 {
		t.Errorf("217 stoji %d puta; želim dan, najviši, najniži, srednjak i oba zabilježena", n)
	}
	zatvorena := arhivaJutara(t)
	zatvorena.Close()
	o.h.SetArhiva(func() *repository.ArhivaRepository { return zatvorena })
	if x = xlsxTekst(t, o.trazi("1", tablicaMjerodavne, razdoblje30Dana).Body.Bytes()); !strings.Contains(x, "samo su iz registra") || !strings.Contains(x, "nije se dao pročitati") {
		t.Error("arhiva se ne čita, a ispod tablice to ne piše")
	}

	o.h.SetArhiva(func() *repository.ArhivaRepository { return nil })
	w = o.trazi("P", tablicaRijeke, razdobljeGodina)
	x = xlsxTekst(t, w.Body.Bytes())
	if strings.Contains(x, "Bez jutarnjeg vodostaja") {
		t.Error("tablica rijeka ima stalne stupce, i prazne")
	}
	for _, zeli := range []string{"Mura, Drava i Dunav", "Batina", "Arhiva vodostaja na ovom računalu nije otvorena, pa starijih dana u tablici", "U registru nema letava sa šiframa: gornja-radgona,"} {
		if !strings.Contains(x, zeli) {
			t.Errorf("tablica rijeka: nema „%s”", zeli)
		}
	}
	if ime := w.Header().Get("Content-Disposition"); !strings.Contains(ime, "jutarnji-vodostaji-mura-drava-dunav-"+o.danas.Format("2006")+".xlsx") {
		t.Errorf("ime datoteke %s", ime)
	}
}

// U tablici područja letva bez jutra nema stupac, a kad ga nema nijedna,
// tablica se ne slaže.
func TestJutarnjiXLSXBezPraznihLetava(t *testing.T) {
	o := novaOkolinaJutara(t)
	x := xlsxTekst(t, o.trazi("1", tablicaMjerodavne, razdoblje30Dana).Body.Bytes())
	for _, zeli := range []string{"<v>217</v>", "Bez jutarnjeg vodostaja u ovom razdoblju: Primjerska Luka.", "pa starijih dana i letava u tablici"} {
		if !strings.Contains(x, zeli) {
			t.Errorf("nema „%s”", zeli)
		}
	}
	if n := strings.Count(x, "Primjerska Luka"); n != 1 {
		t.Errorf("Primjerska Luka piše %d puta, želim samo ispod tablice", n)
	}
	w := o.trazi("1", tablicaMjerodavne, "2025")
	if u, err := url.Parse(w.Header().Get("Location")); err != nil || w.Code != http.StatusSeeOther ||
		!strings.Contains(u.Query().Get("error"), "Tablica nije složena: u tom razdoblju nijedna od odabranih letava nema jutarnji vodostaj") {
		t.Errorf("%d %s", w.Code, w.Header().Get("Location"))
	}
}

// Dunav, Drava i Mura te mali vodotoci zasebne su datoteke. Letva samo s ručnim
// očitanjem ima stupac i kad je na ustavi, a ne na dionici, i s njom ona s
// druge strane.
func TestJutarnjiXLSXPodjele(t *testing.T) {
	o := novaOkolinaJutara(t)
	postaje := repository.NewStationRepository(o.baza, ledger.New(o.baza, "test"))
	uzvodno, nizvodno := &models.Station{ID: uuid.New(), Code: "p-uzvodno", Name: "Ustava Proba (uzvodno)", Watercourse: "Mala"},
		&models.Station{ID: uuid.New(), Code: "p-nizvodno", Name: "Ustava Proba (nizvodno)", Watercourse: "Zadnja"}
	for _, st := range []*models.Station{uzvodno, nizvodno} {
		if err := postaje.CreateStation(context.Background(), st); err != nil {
			t.Fatal(err)
		}
	}
	rd := ocitanjeP(uDanu(o.danas.AddDate(0, 0, -2), 7, 10).UTC(), 143, models.ReadingSourceManual)
	rd.StationID = uzvodno.ID.String()
	if err := o.rs.Create(context.Background(), &rd); err != nil {
		t.Fatal(err)
	}
	objekti := func(_ context.Context, sektor string, podrucje int) ([]models.Structure, error) {
		if sektor != "P" || podrucje == 1 {
			return nil, os.ErrNotExist
		}
		return []models.Structure{{Kind: models.StructureKindSluice, AreaID: 2, StationID: uzvodno.ID.String(), StationDownID: nizvodno.ID.String()},
			{Kind: models.StructureKindEmbankment, AreaID: 2, StationID: o.brod.ID.String()}}, nil
	}
	o.h.SetJutarnji(nil, nil, nil, objekti)
	danas := o.danas.Format("2006-01-02") + ".xlsx"
	for _, x := range []struct {
		podrucje, tablica, ime string
		ima, nema              []string
	}{
		{"P", tablicaMali, "mali-vodotoci-sektor-p", []string{"Mali vodotoci, Sektor P", "BP 1", "BP 2", "<v>217</v>", "<v>143</v>", "Ustava Proba (nizvodno)", "ovom razdoblju: BP 1: Primjerska Luka."}, []string{"Batina"}},
		{"2", tablicaMali, "mali-vodotoci-bp-2", []string{"Mali vodotoci, BP 2 Drugi sliv", "<v>143</v>"}, []string{"Područje", "Primjerski Brod"}},
		{"2", tablicaDunav, "dunav", []string{"Dunav, BP 2 Drugi sliv", "Batina"}, []string{"Ustava Proba", "gornja-radgona"}},
		{"P", tablicaDravaMura, "drava-mura", []string{"Drava i Mura, Sektor P", "gornja-radgona", "botovo"}, []string{"Batina", "bratislava"}},
	} {
		w := o.trazi(x.podrucje, x.tablica, razdoblje30Dana)
		if ime := w.Header().Get("Content-Disposition"); !strings.Contains(ime, `"jutarnji-vodostaji-`+x.ime+"-30-dana-do-"+danas+`"`) {
			t.Fatalf("%s: %d, ime datoteke %s", x.tablica, w.Code, ime)
		}
		s := xlsxTekst(t, w.Body.Bytes())
		for _, zeli := range x.ima {
			if !strings.Contains(s, zeli) {
				t.Errorf("%s %s: nema „%s”", x.tablica, x.podrucje, zeli)
			}
		}
		for _, ne := range x.nema {
			if strings.Contains(s, ne) {
				t.Errorf("%s %s: piše „%s”", x.tablica, x.podrucje, ne)
			}
		}
	}
	for tablica, zeli := range map[string]string{tablicaMali: "registar letava trenutno se ne može pročitati", tablicaMjerodavne: ""} {
		w := o.trazi("1", tablica, razdoblje30Dana)
		u, err := url.Parse(w.Header().Get("Location"))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(u.Query().Get("error"), zeli) || (zeli == "") != (w.Code == http.StatusOK) {
			t.Errorf("%s bez registra objekata: %d %s", tablica, w.Code, u)
		}
	}
}

// Cijela prošla godina ide u datoteku s oznakom te godine.
func TestJutarnjiXLSXProslaGodina(t *testing.T) {
	o := novaOkolinaJutara(t)
	arh := arhivaJutara(t, satniZapis{"p-luka", time.Date(2025, 6, 3, 7, 0, 0, 0, models.Zagreb), 88, "p"})
	o.h.SetArhiva(func() *repository.ArhivaRepository { return arh })
	w := o.trazi("1", tablicaMjerodavne, "2025")
	if ime := w.Header().Get("Content-Disposition"); !strings.Contains(ime, "jutarnji-vodostaji-bp-1-2025.xlsx") {
		t.Fatalf("%d, ime datoteke %s", w.Code, ime)
	}
	x := xlsxTekst(t, w.Body.Bytes())
	for _, zeli := range []string{"Siječanj 2025.", "Prosinac 2025.", "Godina 2025.", "Cijela godina"} {
		if !strings.Contains(x, zeli) {
			t.Errorf("nema „%s”", zeli)
		}
	}
	if strings.Contains(x, "Do danas") || strings.Contains(x, "2026.") {
		t.Error("u tablici prošle godine stoji nešto iz tekuće")
	}
}

// Što se ne može složiti vraća na Letve s rečenicom što učiniti.
func TestJutarnjiXLSXBezTablice(t *testing.T) {
	o := novaOkolinaJutara(t)
	provjeri := func(podrucje, tablica, razdoblje, zeli string) {
		t.Helper()
		w := o.trazi(podrucje, tablica, razdoblje)
		u, err := url.Parse(w.Header().Get("Location"))
		if err != nil || w.Code != http.StatusSeeOther || u.Path != "/stations" || !strings.Contains(u.Query().Get("error"), zeli) {
			t.Errorf("%s/%s/%s: %d %s, želim „%s”", podrucje, tablica, razdoblje, w.Code, u, zeli)
		}
	}
	provjeri("1", "", "30", "odaberi tablicu")
	provjeri("1", "sve", "30", "odaberi tablicu")
	provjeri("1", tablicaMjerodavne, "2199-01", "odaberi razdoblje")
	provjeri("9", tablicaMjerodavne, "30", "odaberi područje")
	provjeri("9", tablicaDunav, "30", "odaberi područje")
	provjeri("2", tablicaMjerodavne, "30", "nijedna letva nije vezana uz dionicu")
	provjeri("2", tablicaMali, "30", "na odabranom području nema malih vodotoka. Odaberi „Dunav” ili „Drava i Mura”.")
	if _, err := o.baza.Exec(`ALTER TABLE watercourses RENAME TO vode_sklonjene`); err != nil {
		t.Fatal(err)
	}
	provjeri("1", tablicaMjerodavne, "30", "registar letava trenutno se ne može pročitati")
	o.baza.Close()
	provjeri("1", tablicaMjerodavne, "30", "registar letava trenutno se ne može pročitati")
}

// Kroz pravi poslužitelj: obrazac je na popisu letava, a ruta vraća datoteku
// i kad u registru nema nijedne letve s popisa.
func TestJutarnjiVodostajiKrozServer(t *testing.T) {
	p := noviPosluziteljStadija(t)
	if _, err := p.baza.Exec(`INSERT INTO sectors (id, name, vgo_name, center_cop) VALUES ('P', 'Sektor P', 'VGO Primjerovo', 'COP Primjerovo')`); err != nil {
		t.Fatal(err)
	}
	if _, err := p.baza.Exec(`INSERT INTO areas (id, sector_id, name, vgi_name, subcenter) VALUES (91, 'P', 'Prvi sliv', 'VGI Prvi', '')`); err != nil {
		t.Fatal(err)
	}
	stranica := string(p.dohvati(t, "/stations"))
	for _, zeli := range []string{`action="/stations/jutarnji.xlsx"`, `<option value="P">Cijeli sektor P</option>`, `<option value="91">BP 91 Prvi sliv</option>`,
		"<legend class=\"form-label\">Tablica</legend>", `value="dunav" checked>`, `value="drava-mura"><span><strong>Drava i Mura</strong>`, `value="mali-vodotoci"><span>`,
		`value="rijeke"><span><strong>Mura, Drava i Dunav</strong></span>`, `value="mjerodavne"><span>`} {
		if !strings.Contains(stranica, zeli) {
			t.Errorf("na stranici Letve nema %s", zeli)
		}
	}
	if n := strings.Count(stranica, "Ispis na A4 ili A3"); n != 4 || strings.Contains(stranica, "Ispis na A3") {
		t.Errorf("ispis na A4 ili A3 piše uz %d tablica, želim uz sve osim zajedničke", n)
	}
	if !regexp.MustCompile(`<option value="30">Zadnjih 30 dana</option>\s*<option value="godina">Godina \d{4}\. do danas</option>\s*<option value="\d{4}">Cijela \d{4}\.</option>`).MatchString(stranica) {
		t.Error("iza godine do danas ne nudi se cijela prošla godina")
	}
	// ikona na Očitanjima vodi na isti obrazac, i to otvoren
	adresa := regexp.MustCompile(`href="(/stations[^"#]*)#jutarnji" title="Jutarnji vodostaji u Excelu"`).FindStringSubmatch(string(p.dohvati(t, "/readings")))
	if adresa == nil {
		t.Fatal("na Očitanjima nema ikone za jutarnje vodostaje")
	}
	const otvoren = `id="jutarnji" open>`
	if strings.Contains(stranica, otvoren) || !strings.Contains(string(p.dohvati(t, adresa[1])), otvoren) {
		t.Error("obrazac treba biti otvoren samo kad se dođe ikonom s Očitanja")
	}
	x := xlsxTekst(t, p.dohvati(t, "/stations/jutarnji.xlsx?podrucje=91&tablica=rijeke&razdoblje=30"))
	if !strings.Contains(x, "U registru nema letava sa šiframa") {
		t.Error("ne piše da letava s popisa nema u registru")
	}
}

func TestMaticniObjekti(t *testing.T) {
	o, ctx := novaOkolinaJutara(t), context.Background()
	if ob, err := (&Server{}).maticniObjekti(ctx, "P", 0); err != nil || ob != nil {
		t.Errorf("bez registra objekata: %v %v", ob, err)
	}
	if _, err := o.baza.Exec(`INSERT INTO structures (id, code, name, kind, sector_id, area_id, prate_podrucja, created_at, updated_at) VALUES
		(?, 'p-ustava', 'Ustava Proba', 'USTAVA', 'P', 2, '[1]', '2026-01-01 00:00:00', '2026-01-01 00:00:00')`, uuid.NewString()); err != nil {
		t.Fatal(err)
	}
	s := &Server{structureService: service.NewStructureService(repository.NewStructureRepository(o.baza, ledger.New(o.baza, "test")))}
	for podrucje, zeli := range map[int]int{0: 1, 1: 0, 2: 1} {
		if ob, err := s.maticniObjekti(ctx, "P", podrucje); err != nil || len(ob) != zeli {
			t.Errorf("područje %d: %d objekata, želim %d (%v)", podrucje, len(ob), zeli, err)
		}
	}
}

// Blagdani se čitaju iz postavki; kad se ne daju pročitati, to piše ispod
// tablice.
func TestNeradniDaniJutara(t *testing.T) {
	h := &StationsHandler{}
	uskrsni := danP(4, 6)
	var tab tablicaJutra
	h.upisiNeradne(context.Background(), &tab)
	if !tab.Neradni(uskrsni) || !tab.Neradni(danP(2, 7)) || tab.Neradni(danP(2, 9)) || len(tab.Napomene) != 0 {
		t.Error("bez postavki vrijede zakonski blagdani i vikendi")
	}
	h.SetJutarnji(nil, nil, func(context.Context) (obracun.Kalendar, error) { return nil, os.ErrNotExist }, nil)
	h.upisiNeradne(context.Background(), &tab)
	if tab.Neradni(uskrsni) || !tab.Neradni(danP(2, 7)) || len(tab.Napomene) != 1 {
		t.Errorf("blagdani se ne čitaju: napomene %v", tab.Napomene)
	}
}

// Kad preglednik odustane, datoteka se ne slaže.
func TestJutarnjiXLSXPrekinut(t *testing.T) {
	o := novaOkolinaJutara(t)
	ctx, prekini := context.WithCancel(context.Background())
	o.h.SetJutarnji(nil, func(context.Context, string) ([]models.KvarUredjaja, error) { prekini(); return nil, nil }, nil, nil)
	w := httptest.NewRecorder()
	o.h.JutarnjiXLSX(w, httptest.NewRequest(http.MethodGet, "/stations/jutarnji.xlsx?podrucje=1&tablica=mjerodavne&razdoblje=30", nil).WithContext(ctx))
	if w.Body.Len() != 0 || w.Header().Get("Location") != "" {
		t.Errorf("odgovor na prekinut zahtjev: %d znakova", w.Body.Len())
	}
}
