package web

import (
	"context"
	"maps"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
	"gocop/internal/prognoza"
)

// upisiTudu dodaje u bazu tuđu prognozu letve: vrijednosti redom po danima u 7 h.
func upisiTudu(t *testing.T, put, izvor, letva string, izdano int64, ciljevi []int64, cm ...float64) {
	t.Helper()
	db, err := prognoza.Otvori(put)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for i, v := range cm {
		if _, err := db.Exec(`INSERT OR REPLACE INTO tude (izvor, letva, izdano, ciljni, vrijednost, raspon) VALUES (?, ?, ?, ?, ?, 0)`,
			izvor, letva, izdano, ciljevi[i], v); err != nil {
			t.Fatal(err)
		}
	}
}

// bazaSTudima ima dva izdanja izmišljenih letava s-donja i s-gornja (satStarog i
// satNovog), a s-donja uz novo i mađarsku, srpsku i austrijsku prognozu.
func bazaSTudima(t *testing.T) string {
	t.Helper()
	put := bazaPrognozaIzmisljena(t, satNovog)
	db, err := prognoza.Otvori(put)
	if err != nil {
		t.Fatal(err)
	}
	var staro []prognoza.Izdana
	for sat := int64(0); sat <= 48; sat++ {
		staro = append(staro, prognoza.Izdana{Letva: "s-donja", Velicina: "vodostaj", Izdano: satStarog, Ciljni: satStarog + sat,
			Vrijednost: 60, Dolje: 55, Gore: 65, Model: "proba"})
	}
	if err := prognoza.SpremiIzdane(db, staro); err != nil {
		t.Fatal(err)
	}
	db.Close()
	_, ciljevi := daniPregleda(satOdEpohe(satNovog))
	upisiTudu(t, put, prognoza.Podrijetlo, "s-donja", satNovog-2, ciljevi, 133.4, 141.6, 150)
	upisiTudu(t, put, prognoza.PodrijetloHidmet, "s-donja", satNovog-7, ciljevi, 120, 127.5)
	upisiTudu(t, put, prognoza.PodrijetloNOEL, "s-donja", satNovog-3, ciljevi, 99)
	return put
}

// tudeUTablici su mađarske i srpske vrijednosti letve u tablici na Prognozama,
// po službi i satu.
func tudeUTablici(h *PrognozeHandler, letva string, ciljevi []int64) map[string]string {
	out := map[string]string{}
	for _, l := range podaciRanijeg(h, 0).Letve {
		for i, d := range l.Dani {
			for _, tc := range d.Tude {
				if l.Kod == letva && tc.Klasa != "at" {
					out[tc.Klasa+" "+satOdEpohe(ciljevi[i]).String()] = tc.Cm
				}
			}
		}
	}
	return out
}

// Graf letve pokazuje mađarsku i srpsku prognozu iz istog izdanja i s istim
// brojevima kao tablica na Prognozama. Austrijska ostaje samo u tablici.
func TestTudeNaGrafuIsteKaoUTablici(t *testing.T) {
	_, ciljevi := daniPregleda(satOdEpohe(satNovog))
	h := rukovateljBaze(t, bazaSTudima(t))
	p := h.PrikazZaLetvu(context.Background(), "s-donja", "vodostaj")
	if p == nil || len(p.Tude) != 2 || p.TudeNeProcitane != "" {
		t.Fatalf("prognoza za graf: %+v", p)
	}
	if hu, rs := p.Tude[0], p.Tude[1]; hu.Naziv != "mađarska" || !hu.Izdano.Equal(satOdEpohe(satNovog-2)) ||
		rs.Naziv != "srpska" || !rs.Izdano.Equal(satOdEpohe(satNovog-7)) {
		t.Errorf("nazivi i vrijeme izdanja: %+v", p.Tude)
	}
	naGrafu := map[string]string{}
	for _, niz := range p.Tude {
		for _, q := range niz.Tocke {
			naGrafu[niz.Klasa+" "+q.Kad.String()] = cmPrognoze(q.Vrijednost)
		}
	}
	if uTablici := tudeUTablici(h, "s-donja", ciljevi); len(uTablici) != 5 || !maps.Equal(naGrafu, uTablici) {
		t.Errorf("na grafu %v\nu tablici %v", naGrafu, uTablici)
	}
}

// Letva bez tuđih prognoza ih nema ni na grafu.
func TestLetvaBezTudihNemaIhNaGrafu(t *testing.T) {
	h := rukovateljBaze(t, bazaSTudima(t))
	if p := h.PrikazZaLetvu(context.Background(), "s-gornja", "vodostaj"); p == nil || len(p.Tude) != 0 {
		t.Errorf("letva bez tuđih prognoza: %+v", p)
	}
}

// Uz ranije izdanje stoji tuđa prognoza koju je izdavač tada imao, a ne ona koja
// je stigla poslije.
func TestTudeNaGrafuRanijegIzdanja(t *testing.T) {
	put := bazaSTudima(t)
	_, ciljevi := daniPregleda(satOdEpohe(satStarog))
	upisiTudu(t, put, prognoza.PodrijetloHidmet, "s-donja", satStarog-6, ciljevi, 75)
	// Izdavač je imao srpsku od 6 h prije; novija je stigla poslije izdanja.
	upisiTudu(t, put, prognoza.PodrijetloHidmet, "s-donja", satStarog-1, ciljevi, 999)
	db, err := prognoza.Otvori(put)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := prognoza.SpremiZapisIzdanja(db, prognoza.ZapisIzdanja{Izdano: satStarog, Cvor: "cvor-izdavac", Nastalo: satOdEpohe(satStarog),
		Tude: map[string]int64{prognoza.PodrijetloHidmet: satStarog - 6}}); err != nil {
		t.Fatal(err)
	}
	db.Close()
	h := rukovateljBaze(t, put)
	p := h.prikazLetve(context.Background(), h.citacBaze().Na(satStarog), "s-donja", "vodostaj")
	if p == nil || !p.Izdano.Equal(satOdEpohe(satStarog)) || len(p.Tude) != 1 {
		t.Fatalf("ranije izdanje: %+v", p)
	}
	if rs := p.Tude[0]; rs.Klasa != "rs" || rs.Tocke[0].Vrijednost != 75 || !rs.Izdano.Equal(satOdEpohe(satStarog-6)) {
		t.Errorf("srpska uz ranije izdanje: %+v", rs)
	}
}

// Kad se tuđe prognoze ne daju pročitati, naša se i dalje crta, a ispod grafa
// piše kratka poruka. Uzrok je u dnevniku programa.
func TestTudeNeProcitaneNeRuseGraf(t *testing.T) {
	c := citacBezTablice(t, bazaSTudima(t), "tude")
	dnevnik := hvatajDnevnik(t)
	h := NewPrognozeHandler(nil, func() *CitacPrognoza { return c }, nil)
	p := h.PrikazZaLetvu(context.Background(), "s-donja", "vodostaj")
	const poruka = "Mađarska i srpska prognoza trenutačno se ne daju pročitati."
	if p == nil || len(p.Tocke) < 2 || len(p.Tude) != 0 || p.TudeNeProcitane != poruka {
		t.Fatalf("prognoza bez tuđih: %+v", p)
	}
	if !strings.Contains(dnevnik.String(), "no such table: tude") {
		t.Errorf("uzrok nije u dnevniku: %q", dnevnik.String())
	}
	html := iscrtaj(t, "reading_history.html", ReadingHistoryData{CurrentUser: &models.User{FullName: "Iva Ivić"}, GaugeName: "Primjerovo",
		Chart: crtajNizSPrognozom(nizOcitanja(p.Izdano, 24), "vodostaj", nil, nil, p)})
	if !strings.Contains(html, `class="prognoza-crta"`) || !strings.Contains(html, poruka) || strings.Contains(html, "tuda-prognoza") {
		t.Error("graf bez tuđih prognoza nema našu crtu ili poruku")
	}
	if got := porukaNeprocitanihTudih(izvoriGrafa()[1:]); got != "Srpska prognoza trenutačno se ne da pročitati." {
		t.Errorf("poruka za jednu službu: %q", got)
	}
}

// Stranica letve i Prognoze traže isti modul: tko ne vidi tuđe prognoze u
// tablici, ne vidi ih ni na grafu.
func TestTudeNaGrafuIstoPravoKaoTablica(t *testing.T) {
	tablica := moduleForPath("/prognoze")
	for _, put := range []string{"/readings/station/primjerovo", "/readings/station/primjerovo/graf"} {
		if m := moduleForPath(put); m == "" || m != tablica {
			t.Errorf("%s traži modul %q, a tablica %q", put, m, tablica)
		}
	}
}

// saTudima dodaje prognozi izmišljene tuđe vrijednosti u 7 h: mađarsku ispod
// naše i srpsku iznad nje.
func saTudima(p *PrognozaNiza, hu, rs float64) *PrognozaNiza {
	niz := func(klasa, naziv string, pomak float64) TudaPrognoza {
		t := TudaPrognoza{Klasa: klasa, Naziv: naziv, Izdano: p.Izdano.Add(-20 * time.Hour)}
		for _, q := range p.Tocke {
			if z := q.Kad.In(models.Zagreb); z.Hour() == 7 {
				v := q.Vrijednost + pomak
				t.Tocke = append(t.Tocke, TockaPrognoze{Kad: q.Kad, Vrijednost: v, Dolje: v, Gore: v})
			}
		}
		return t
	}
	p.Tude = []TudaPrognoza{niz("hu", "mađarska", hu), niz("rs", "srpska", rs)}
	return p
}

// Os obuhvaća i tuđe vrijednosti, a crte tuđih idu prije naše, da ih naša
// prekrije. Mađarska ima kružiće, a srpska rombove.
func TestTudeNaGrafuOsIOznake(t *testing.T) {
	izdano := time.Date(2026, 12, 25, 12, 0, 0, 0, models.Zagreb)
	sVremenomGrafa(t, izdano)
	for oblik, crtaj := range oblikeGrafa {
		bez := crtaj(nizOcitanja(izdano, 48), "vodostaj", nil, nil, nizPrognoze(izdano, 96))
		c := crtaj(nizOcitanja(izdano, 48), "vodostaj", nil, nil, saTudima(nizPrognoze(izdano, 96), -180, 900))
		if c.Min > 167 || c.Max < 1390 || bez.Max > 800 {
			t.Errorf("%s: os od %d do %d, a bez tuđih do %d", oblik, c.Min, c.Max, bez.Max)
		}
		html := iscrtaj(t, "reading_history.html", ReadingHistoryData{CurrentUser: &models.User{FullName: "Ana Anić"}, GaugeName: "Primjerovo", Chart: c})
		hu, rs := dioTeksta(html, `<g class="tuda-prognoza tuda-hu">`, "</g>"), dioTeksta(html, `<g class="tuda-prognoza tuda-rs">`, "</g>")
		if strings.Count(hu, "<circle") != 4 || strings.Count(rs, `<path class="tuda-tocka"`) != 4 || strings.Contains(rs, "<circle") {
			t.Errorf("%s: oznake mađarske i srpske:\n%s\n%s", oblik, hu, rs)
		}
		if strings.Index(html, "tuda-hu") > strings.Index(html, `class="prognoza-crta"`) {
			t.Errorf("%s: tuđa crta je preko naše", oblik)
		}
	}
}

// Tuđe vrijednosti od prije početka grafa ne crtaju se lijevo od osi.
func TestTudePrijePocetkaGrafaSeNeCrtaju(t *testing.T) {
	zadnje := time.Date(2026, 12, 25, 15, 0, 0, 0, models.Zagreb)
	sVremenomGrafa(t, zadnje)
	c := crtajNizSPrognozom(nizOcitanja(zadnje, 48), "vodostaj", nil, nil, saTudima(nizPrognoze(zadnje.AddDate(0, 0, -5), 8*24), 5, 9))
	if len(c.Tude) != 2 || len(c.Tude[0].Oznake) != 5 {
		t.Fatalf("tuđe crte: %+v", c.Tude)
	}
	for _, o := range c.Tude[0].Oznake {
		if o.X < c.Lijevo {
			t.Errorf("oznaka izlazi iz grafa: %+v", o)
		}
	}
	prije := []TudaPrognoza{{Klasa: "hu", Tocke: []TockaPrognoze{{Kad: zadnje.Add(-time.Hour)}}}}
	if stare := tudeOd(prije, zadnje); stare != nil {
		t.Errorf("prognoza koja je cijela prije grafa: %+v", stare)
	}
}

// Brojevi uz našu prognozu i natpisi pragova ne stoje preko oznaka tuđih
// prognoza dok za njih ima drugog mjesta.
func TestBrojeviSeMicuOdTudihOznaka(t *testing.T) {
	izdano := time.Date(2026, 12, 25, 12, 0, 0, 0, models.Zagreb)
	sVremenomGrafa(t, izdano)
	for oblik, crtaj := range oblikeGrafa {
		for _, pomak := range []float64{12, 25, 40, 60} {
			prog := saTudima(stalnaPrognoza(izdano, 96, 322, 8), -pomak, pomak)
			c := crtaj(mirnaOcitanja(izdano, 48, 322, 100, 700), "vodostaj", stSPragovima(cmPtr(500), nil, nil, nil), nil, prog)
			if len(c.Prognoza7h) != 4 {
				t.Fatalf("%s, %v cm: vrijednosti u 7 h %d", oblik, pomak, len(c.Prognoza7h))
			}
			for _, o := range c.Prognoza7h {
				if preklapaIjedan(o.mjesto(fontOznakePrognoze(c.Uzak)).okvir(fontOznakePrognoze(c.Uzak)), okviriTudih(c)) {
					t.Errorf("%s, %v cm: broj %s stoji preko tuđe oznake", oblik, pomak, o.Tekst)
				}
			}
		}
	}
}

// dioTeksta je dio teksta od oznake od do oznake do, ili prazno.
func dioTeksta(s, od, do string) string {
	_, s, ima := strings.Cut(s, od)
	if !ima {
		return ""
	}
	s, _, _ = strings.Cut(s, do)
	return s
}
