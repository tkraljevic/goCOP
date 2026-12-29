package web

import (
	"context"
	"errors"
	stdhtml "html"
	"math"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"gocop/internal/led"
	"gocop/internal/models"
	"gocop/internal/pomocnik"
	"gocop/internal/prognoza"
	"gocop/internal/snijeg"
)

// izdanoPomocnika je izmišljeno izdanje: 10. 3. 2026. u 7 h našeg vremena
var izdanoPomocnika = time.Date(2026, 3, 10, 6, 0, 0, 0, time.UTC)

// bazaPomocnika je mala baza prognoza s izmišljenim letvama i brojevima:
// p-donja se računa iz p-gornje (satni lanac do 96 h i dnevni model do 6.
// dana), p-tiha nema prognoze, uz izdanje su kiša međusliva P1, izbor
// inačice, napomene i mađarska prognoza u izdanju i stigla poslije
func bazaPomocnika(t *testing.T) string {
	t.Helper()
	put := filepath.Join(t.TempDir(), "prognoze.db")
	db, err := prognoza.Otvori(put)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	sat := izdanoPomocnika.Unix() / 3600
	if err := prognoza.Spremi(db, []prognoza.Pojas{{Letva: "p-donja", Velicina: "vodostaj", Od: -200, Do: 900, Rasap: 8,
		Ulazi: []prognoza.Ulaz{{Letva: "p-gornja", Velicina: "vodostaj", PomakH: 6, Sirina: 3, Nagib: 1}}}},
		"2026-03-01T10:00:00+01:00"); err != nil {
		t.Fatal(err)
	}
	var izdane []prognoza.Izdana
	for h := int64(0); h <= 96; h++ {
		v := 200 + float64(h)
		izdane = append(izdane,
			prognoza.Izdana{Letva: "p-donja", Velicina: "vodostaj", Izdano: sat, Ciljni: sat + h, Vrijednost: v,
				Dolje: v - float64(h)/4, Gore: v + float64(h)/4, Model: prognoza.ModelLanac},
			prognoza.Izdana{Letva: "p-gornja", Velicina: "vodostaj", Izdano: sat, Ciljni: sat + h, Vrijednost: 150,
				Dolje: 150, Gore: 150, Model: prognoza.ModelLanac})
	}
	if err := prognoza.SpremiIzdane(db, izdane); err != nil {
		t.Fatal(err)
	}
	var dnevne []prognoza.DnevnaIzdana
	for d := 0; d <= 6; d++ {
		dnevne = append(dnevne, prognoza.DnevnaIzdana{Letva: "p-donja", Izdano: sat, Dan: d, Ciljni: sat + int64(24*d),
			Vrijednost: 210 + float64(10*d), Dolje: 200, Gore: 260, Q: 40, ImaQ: d == 1})
	}
	if err := prognoza.SpremiDnevne(db, dnevne); err != nil {
		t.Fatal(err)
	}
	if err := prognoza.SpremiIzbor(db, sat, map[string]prognoza.Izbor{
		"p-donja": {Inacica: 1, Opis: "rezerva: p-gornja umjesto p-gornja"}, "preneseno:p-donja": {Inacica: 1, Opis: "p-gornja|4|3|0"},
		"oborina": {Inacica: 1, Opis: "prognoza računa s kišom"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := prognoza.SpremiZapisIzdanja(db, prognoza.ZapisIzdanja{Izdano: sat, Cvor: "cvor-p",
		Tude: map[string]int64{prognoza.Podrijetlo: sat - 5},
		Kisa: map[string]prognoza.DnevniNiz{prognoza.OborinaKljuc("P1"): {-1: 2.5, 0: 1, 1: 4},
			prognoza.OborinaKljuc("kisomjer:p-mjesto"): {0: 9}},
		Upozorenja: []prognoza.Upozorenje{
			{Vrsta: prognoza.VrstaBezPrognoze, Tezina: prognoza.TezinaUpozorenje, Letva: "p-tiha", Opis: "nema mjerenja"},
			{Vrsta: prognoza.VrstaUlaz, Tezina: prognoza.TezinaUpozorenje, Letva: "p-gornja", Zadnje: sat - 3,
				Upitno: []prognoza.Upitno{{Letva: "p-donja", OdSata: 12}}},
			{Vrsta: prognoza.VrstaKisa, Tezina: prognoza.TezinaNapomena, Opis: "kiša kasni"}}}); err != nil {
		t.Fatal(err)
	}
	for _, x := range []struct {
		izdano, ciljni int64
		cm             float64
	}{{sat - 5, sat + 25, 300}, {sat - 5, sat + 49, 310}, {sat - 5, sat - 6, 290}, {sat + 2, sat + 25, 305}} {
		if _, err := db.Exec(`INSERT INTO tude (izvor, letva, izdano, ciljni, vrijednost, raspon) VALUES (?, 'p-donja', ?, ?, ?, 10)`,
			prognoza.Podrijetlo, x.izdano, x.ciljni, x.cm); err != nil {
			t.Fatal(err)
		}
	}
	return put
}

// posluziteljPomocnika je poslužitelj s bazom prognoza i stranicom
// Prognoze, kao nakon setupRoutes
func posluziteljPomocnika(t *testing.T, put string) *Server {
	t.Helper()
	c, err := OtvoriPrognoze(put)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	s := &Server{prognoze: c}
	s.prognozeH = NewPrognozeHandler(nil, s.Prognoze, nil)
	return s
}

// Pomoćnik dobiva isti niz koji stoji na zaslonu (tablica, graf letve), uz
// satni lanac i dnevni model zasebno, napomene i izbor kao na kartici, i
// letve bez prognoze.
func TestIzdanjeZaPomocnika(t *testing.T) {
	s := posluziteljPomocnika(t, bazaPomocnika(t))
	ctx := context.Background()
	p := s.PrognozePomocnika()
	izd, err := p.Izdanje(ctx, "p-donja", time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if !izd.UIzdanju || !izd.Izdano.Equal(izdanoPomocnika) || izd.Izdavac != "cvor-p" || izd.Verzija != 1 ||
		izd.Model != "2026-03-01T10:00:00+01:00" || izd.Racuna != "vodostaj" || *izd.SadaCm != 200 || izd.SadaQ != nil ||
		izd.Zastarjelo == "" || izd.Nacin == "" || izd.Nastalo.IsZero() {
		t.Errorf("izdanje: %+v", izd.Izdanje)
	}
	sve, err := p.IzdanjeSvih(ctx, time.Time{})
	i := slices.IndexFunc(sve, func(l pomocnik.LetvaUIzdanju) bool { return l.Letva == "p-donja" })
	if err != nil || i < 0 || !reflect.DeepEqual(sve[i].Izdanje, izd) {
		t.Errorf("sve letve: %v, p-donja na %d", err, i)
	}
	graf := s.prognozeH.PrikazZaLetvu(ctx, "p-donja", "vodostaj")
	for i, tocka := range graf.Tocke[1:] {
		z := izd.Zaslon[i+1]
		if !z.Ima || z.Vrijednost != tocka.Vrijednost || z.Dolje != tocka.Dolje || z.Gore != tocka.Gore {
			t.Fatalf("sat %d: na zaslonu %+v, graf %+v", i+1, z, tocka)
		}
	}
	if len(izd.Zaslon) != SatiPrikaza+1 || izd.Zaslon[24].Model != oznakaSatnog.Naslov ||
		izd.Zaslon[SatiPrikaza].Model != oznakaDnevnog.Naslov {
		t.Errorf("zaslon: %d sati, %+v, %+v", len(izd.Zaslon), izd.Zaslon[24], izd.Zaslon[SatiPrikaza])
	}
	if len(izd.Satni) != 97 || izd.Satni[0].Ima || izd.Satni[48].Vrijednost != 248 || izd.Satni[48].Gore != 260 {
		t.Errorf("satni lanac: %d, %+v", len(izd.Satni), izd.Satni[48])
	}
	if len(izd.Dnevni) != 7 || izd.Dnevni[2].Vrijednost != 230 || izd.Dnevni[1].Q == nil || izd.Dnevni[2].Q != nil {
		t.Errorf("dnevni model: %+v", izd.Dnevni)
	}
	if len(izd.Dani) != prognoza.DnevniDosezi || izd.Dani[0].Kad.In(models.Zagreb).Hour() != 7 || izd.Dani[0].Naslov == "" {
		t.Errorf("stupci dana: %+v", izd.Dani)
	}
	if len(izd.Napomene) != 1 || !izd.Napomene[0].Upozorenje || !strings.Contains(izd.Napomene[0].Sto, "p-gornja") ||
		len(izd.Upitno) != 1 || !strings.Contains(izd.Upitno[0], "p-gornja") {
		t.Errorf("napomene: %+v, upitno %v", izd.Napomene, izd.Upitno)
	}
	if izd.Rezerva == "" || !strings.Contains(izd.Preneseno, "prenesena") || izd.KisaModela != "prognoza računa s kišom" ||
		len(izd.Inacice) != 2 || izd.Inacice[0] != (pomocnik.Inacica{Kljuc: "p-donja", Inacica: 1}) {
		t.Errorf("izbor: %q, %q, %q, %+v", izd.Rezerva, izd.Preneseno, izd.KisaModela, izd.Inacice)
	}
	if len(izd.BezPrognoze) != 1 || izd.BezPrognoze[0].Letva != "p-tiha" || !strings.Contains(izd.BezPrognoze[0].Zasto, "nema prognoze") {
		t.Errorf("bez prognoze: %+v", izd.BezPrognoze)
	}

	// izdanje traženog sata nije zastarjelo; letva koje u izdanju nema nosi
	// napomenu koja kaže zašto
	if izd, err := p.Izdanje(ctx, "p-tiha", izdanoPomocnika.Add(2*time.Hour)); err != nil || izd.UIzdanju ||
		izd.Zastarjelo != "" || len(izd.BezPrognoze) != 1 || !izd.Izdano.Equal(izdanoPomocnika) ||
		len(izd.Napomene) != 1 || !strings.Contains(izd.Napomene[0].Sto, "nema prognoze") {
		t.Errorf("letva bez prognoze u traženom izdanju: %+v, %v", izd, err)
	}
	if _, err := p.Izdanje(ctx, "p-donja", izdanoPomocnika.Add(-time.Hour)); !errors.Is(err, pomocnik.ErrBezIzdanja) {
		t.Errorf("prije prvog izdanja: %v", err)
	}
}

// Izdanje koje se ne da pročitati javlja grešku čitanja
func TestIzdanjeZaPomocnikaKvar(t *testing.T) {
	put := bazaPomocnika(t)
	db, err := prognoza.Otvori(put)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`DROP TABLE promasaji`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	if _, err := posluziteljPomocnika(t, put).PrognozePomocnika().Izdanje(context.Background(), "p-donja", time.Time{}); err == nil ||
		errors.Is(err, pomocnik.ErrBezIzdanja) {
		t.Errorf("pokvarena baza: %v", err)
	}
	if k, err := (*CitacPrognoza)(nil).KisaIzdanja(izdanoPomocnika); k != nil || err != nil {
		t.Errorf("kiša bez čitača: %v, %v", k, err)
	}
}

// Bez baze prognoza, bez stranice i bez izdanja pomoćnik to kaže, a kiša
// bez izdanja ima samo karticu.
func TestPrognozaPomocnikaBezBaze(t *testing.T) {
	ctx := context.Background()
	p := (&Server{}).PrognozePomocnika()
	if _, err := p.Izdanje(ctx, "p-donja", time.Time{}); !errors.Is(err, errBezBazePrognoza) {
		t.Errorf("bez baze: %v", err)
	}
	if _, err := p.Tude(ctx, "p-donja", izdanoPomocnika); !errors.Is(err, errBezBazePrognoza) {
		t.Errorf("tuđe bez baze: %v", err)
	}
	if k, err := p.Kisa(ctx, time.Time{}); err != nil || !k.Izdano.IsZero() || len(k.Kartica) != 0 {
		t.Errorf("kiša bez baze: %+v, %v", k, err)
	}
	if _, err := p.Kisa(ctx, izdanoPomocnika); !errors.Is(err, errBezBazePrognoza) {
		t.Errorf("kiša traženog izdanja bez baze: %v", err)
	}
	put := filepath.Join(t.TempDir(), "prognoze.db")
	prazna, err := prognoza.Otvori(put)
	if err != nil {
		t.Fatal(err)
	}
	prazna.Close()
	if _, err := posluziteljPomocnika(t, put).PrognozePomocnika().IzdanjeSvih(ctx, time.Time{}); !errors.Is(err, pomocnik.ErrBezIzdanja) {
		t.Errorf("sve letve bez izdanja: %v", err)
	}
	_, err = posluziteljPomocnika(t, put).PrognozePomocnika().Izdanje(ctx, "p-donja", time.Time{})
	if !errors.Is(err, pomocnik.ErrBezIzdanja) || !strings.Contains(err.Error(), "Ne ponavljaj poziv") {
		t.Errorf("bez izdanja: %v", err)
	}
}

// cmpGreska vraća grešku čitanja kad je ima, inače zadanu
func TestCmpGreska(t *testing.T) {
	kvar := errors.New("kvar")
	if cmpGreska(kvar, pomocnik.ErrBezIzdanja) != kvar || cmpGreska(nil, pomocnik.ErrBezIzdanja) != pomocnik.ErrBezIzdanja {
		t.Error("cmpGreska")
	}
}

// Letva koja nije spojena sa živom vodom stoji među letvama bez prognoze
// s porukom kartice, i uz samu letvu
func TestNepovezanaZaPomocnika(t *testing.T) {
	l := PregledLetve{Letva: "p-donja", Nepovezana: true, Ulazi: []string{"p-gornja"}, PragPovezanosti: 40,
		Sada: map[string]float64{"protok": 12}}
	bez := bezPrognoze(pisacUpozorenja{}, nil, []PregledLetve{l, {Letva: "p-gornja"}}, nil)
	if len(bez) != 1 || bez[0].Zasto != porukaNepovezane(l, nil) || !strings.HasPrefix(bez[0].Zasto, "p-donja sad nije spojen") {
		t.Errorf("bez prognoze: %+v", bez)
	}
	postaje := map[string]models.Station{"p-donja": {Name: "Donja"}, "p-gornja": {Name: "Gornja"}}
	if got := porukaNepovezane(l, postaje); !strings.HasPrefix(got, "Donja sad nije spojen sa živom vodom (Gornja ispod 40") {
		t.Errorf("poruka s imenima: %q", got)
	}
	var out pomocnik.IzdanjeLetve
	PrognozePomocnika{}.letvaIzdanja(&out, l, nizoviIzdanja{}, nil)
	if out.Nepovezana == "" || out.SadaCm != nil || *out.SadaQ != 12 || len(out.Zaslon) != 0 {
		t.Errorf("nepovezana letva: %+v", out)
	}
	// u satu izdanja nije izmjereno: vrijeme zadnjeg mjerenja i izračunati broj
	izdano := time.Date(2026, 12, 5, 6, 0, 0, 0, time.UTC)
	kad := izdano.Add(-time.Hour)
	out = pomocnik.IzdanjeLetve{Izdanje: pomocnik.Izdanje{Izdano: izdano}}
	PrognozePomocnika{}.letvaIzdanja(&out, PregledLetve{Letva: "p-donja", Sada: map[string]float64{"vodostaj": 58},
		SadaKad: kad, Izracunato: map[string]float64{"vodostaj": 94}}, nizoviIzdanja{}, nil)
	if out.SadaKad == nil || !out.SadaKad.Equal(kad) || *out.SadaRacun != 94 || *out.SadaCm != 58 {
		t.Errorf("nije izmjereno: %+v", out)
	}
	// zadnje mjerenje je staro, a izračunati se ne razlikuje: samo vrijeme
	out = pomocnik.IzdanjeLetve{Izdanje: pomocnik.Izdanje{Izdano: izdano}}
	PrognozePomocnika{}.letvaIzdanja(&out, PregledLetve{Letva: "p-donja", Sada: map[string]float64{"vodostaj": 58},
		SadaKad: kad}, nizoviIzdanja{}, nil)
	if out.SadaKad == nil || out.SadaRacun != nil {
		t.Errorf("samo vrijeme: %+v", out)
	}
}

// Letva bez mjerenja ide pomoćniku bez vodostaja i protoka: broj lanca samo
// kao izračunat, uz razlog. Brojevi su izmišljeni.
func TestSadaBezMjerenjaZaPomocnika(t *testing.T) {
	izdano := time.Date(2026, 12, 5, 6, 0, 0, 0, time.UTC)
	out := pomocnik.IzdanjeLetve{Izdanje: pomocnik.Izdanje{Izdano: izdano}}
	PrognozePomocnika{}.letvaIzdanja(&out, PregledLetve{Letva: "p-donja", Sada: map[string]float64{"vodostaj": 94, "protok": 12},
		BezMjerenja: BezMjerenja24h}, nizoviIzdanja{}, nil)
	if out.SadaCm != nil || out.SadaQ != nil || out.SadaRacun == nil || *out.SadaRacun != 94 || out.SadaKad != nil ||
		out.BezMjerenja != BezMjerenja24h {
		t.Errorf("bez mjerenja: %+v", out)
	}
	// lanac polazi od očitanja iz kvara: razlog ide uz broj prognoze
	out = pomocnik.IzdanjeLetve{Izdanje: pomocnik.Izdanje{Izdano: izdano}}
	PrognozePomocnika{}.letvaIzdanja(&out, PregledLetve{Letva: "p-donja", Sada: map[string]float64{"vodostaj": 94},
		SadaKad: izdano.Add(-3 * time.Hour), Izracunato: map[string]float64{"vodostaj": 1400},
		PolaziOdKvara: BezMjerenjaKvar}, nizoviIzdanja{}, nil)
	if out.SadaCm == nil || *out.SadaCm != 94 || out.SadaRacun == nil || *out.SadaRacun != 1400 || out.RacunIzKvara != BezMjerenjaKvar {
		t.Errorf("polazi od kvara: %+v", out)
	}
	// u „sada” je ručno, a mjerni uređaj se s njim ne slaže
	uz := "mjerni uređaj javlja 128 cm, ne slaže se s ručnim očitanjem"
	out = pomocnik.IzdanjeLetve{Izdanje: pomocnik.Izdanje{Izdano: izdano}}
	PrognozePomocnika{}.letvaIzdanja(&out, PregledLetve{Letva: "p-donja", Sada: map[string]float64{"vodostaj": 400},
		UredjajNeSlaze: uz}, nizoviIzdanja{}, nil)
	if out.UredjajNeSlaze != uz {
		t.Errorf("uz ručno: %q", out.UredjajNeSlaze)
	}
}

// Letva odvojenog računa koje u izdanju nema stoji među letvama bez
// prognoze s napomenom izdavača; letva koja u izdanju jest (satni lanac bez
// dnevnog) i ostale napomene odvojenog računa ne ulaze.
func TestOdvojenaBezIzdanjaZaPomocnika(t *testing.T) {
	u := []prognoza.Upozorenje{
		{Vrsta: prognoza.VrstaOdvojeni, Tezina: prognoza.TezinaNapomena, Letva: "p-ricica",
			Opis: "nema dnevne prognoze, jer od 3. 12. u 22 h nema mjerenja"},
		{Vrsta: prognoza.VrstaOdvojeni, Tezina: prognoza.TezinaNapomena, Letva: "p-potok", Opis: "nema prognoze: kvar"},
		{Vrsta: prognoza.VrstaOdvojeni, Tezina: prognoza.TezinaNapomena, Letva: "p-donja", Opis: "nema dnevne prognoze, jer kvar"},
		{Vrsta: prognoza.VrstaOdvojeni, Tezina: prognoza.TezinaNapomena, Letva: "p-jezero", Opis: "nema mjerenja, a prognoza se računa iz uzvodnih letvi"},
		{Vrsta: prognoza.VrstaOdvojeni, Tezina: prognoza.TezinaUpozorenje, Opis: "nema prognoze za nijednu letvu"},
	}
	postaje := map[string]models.Station{"p-ricica": {Name: "Ričica"}}
	pis := pisacUpozorenja{postaje: postaje}
	bez := bezPrognoze(pis, u, []PregledLetve{{Letva: "p-donja"}, {Letva: "p-jezero"}}, postaje)
	if len(bez) != 2 || bez[0].Letva != "p-ricica" || bez[0].Ime != "Ričica" || bez[1].Letva != "p-potok" {
		t.Fatalf("bez prognoze: %+v", bez)
	}
	if !strings.HasPrefix(bez[0].Zasto, "Ričica: nema dnevne prognoze") || !strings.Contains(bez[0].Zasto, "nema mjerenja") {
		t.Errorf("razlog: %q", bez[0].Zasto)
	}
	if n, _ := napomeneLetve(pis, u, "p-ricica"); len(n) != 1 || n[0].Sto != bez[0].Zasto {
		t.Errorf("napomena uz letvu: %+v", n)
	}
	// dva razloga za istu letvu: jedna stavka, razlozi u nastavku
	dva := append(u, prognoza.Upozorenje{Vrsta: prognoza.VrstaOdvojeni, Tezina: prognoza.TezinaNapomena, Letva: "p-ricica",
		Opis: prognoza.OpisBezPrognoze + ": kvar"})
	bez = bezPrognoze(pis, dva, []PregledLetve{{Letva: "p-donja"}, {Letva: "p-jezero"}}, postaje)
	if len(bez) != 2 || !strings.HasPrefix(bez[0].Zasto, "Ričica: nema dnevne prognoze") ||
		!strings.HasSuffix(bez[0].Zasto, " Nema prognoze: kvar.") || strings.Count(bez[0].Zasto, "Ričica") != 1 {
		t.Errorf("dva razloga: %+v", bez)
	}
}

// Tuđa prognoza: izdanje koje je bilo u našem (izdanja.tude) i novije;
// izvori bez prognoze za letvu se ne javljaju
func TestTudeZaPomocnika(t *testing.T) {
	s := posluziteljPomocnika(t, bazaPomocnika(t))
	tude, err := s.PrognozePomocnika().Tude(context.Background(), "p-donja", izdanoPomocnika)
	if err != nil || len(tude) != 1 {
		t.Fatalf("tuđe: %+v, %v", tude, err)
	}
	hu := tude[0]
	sat := izdanoPomocnika.Unix() / 3600
	if hu.Oznaka != "HU" || hu.UIzdanju == nil || hu.Poslije == nil || hu.UIzdanju.Izdano.Unix()/3600 != sat-5 ||
		hu.Poslije.Izdano.Unix()/3600 != sat+2 || len(hu.UIzdanju.Tocke) != 2 || hu.UIzdanju.Tocke[0].Cm != 300 ||
		hu.UIzdanju.Tocke[1].Cm != 310 || hu.UIzdanju.Tocke[0].PlusMin != 10 || hu.Poslije.Tocke[0].Cm != 305 {
		t.Errorf("mađarska: %+v, u izdanju %+v, poslije %+v", hu, hu.UIzdanju, hu.Poslije)
	}
	if izd, tocke, err := (*CitacPrognoza)(nil).TudaLetve(prognoza.Podrijetlo, "p-donja", 0, math.MaxInt64); err != nil || izd != 0 || tocke != nil {
		t.Error("tuđa bez čitača")
	}
	if izd, err := tudeIzdanje(0, nil, nil); izd != nil || err != nil {
		t.Errorf("tuđe izdanje bez točaka: %+v, %v", izd, err)
	}
	s.Prognoze().Close()
	if _, _, err := s.Prognoze().TudaLetve(prognoza.Podrijetlo, "p-donja", 0, math.MaxInt64); err == nil {
		t.Error("tuđa iz zatvorene baze nije javila grešku")
	}
}

// Kad se tuđe prognoze ne daju pročitati, usporedba javlja grešku, a ne da
// tuđe prognoze za letvu nema.
func TestTudeZaPomocnikaNeprocitane(t *testing.T) {
	put := bazaPomocnika(t)
	s := posluziteljPomocnika(t, put)
	c := citacBezTablice(t, put, "tude")
	s.prognoze = c
	if tude, err := s.PrognozePomocnika().Tude(context.Background(), "p-donja", izdanoPomocnika); err == nil {
		t.Errorf("nepročitane tuđe prognoze: %+v bez greške", tude)
	}
	if skupine, err := s.PrognozePomocnika().Skupine(context.Background(), izdanoPomocnika); err == nil {
		t.Errorf("nepročitane tuđe prognoze: skupine %+v bez greške", skupine)
	}
}

// Kad se kiša izdanja ili izbor rezervi ne daju pročitati, pomoćnik to javlja
// uz izdanje; kad se daju, oznake nema.
func TestKisaIzdanjaNeprocitanaZaPomocnika(t *testing.T) {
	ctx := context.Background()
	for _, x := range []struct {
		tablica       string
		kisa, rezerve bool
	}{{"", false, false}, {"kisa_izdanja", true, false}, {"izbor", true, true}} {
		put := bazaPomocnika(t)
		s := posluziteljPomocnika(t, put)
		if x.tablica != "" {
			s.prognoze = citacBezTablice(t, put, x.tablica)
		}
		k, err := s.PrognozePomocnika().Kisa(ctx, izdanoPomocnika)
		if err != nil || k.Izdano.IsZero() || k.IzdanjeNeprocitano != x.kisa {
			t.Errorf("bez tablice %q: kiša izdana %v, nepročitano %v, greška %v", x.tablica, k.Izdano, k.IzdanjeNeprocitano, err)
		}
		izd, err := s.PrognozePomocnika().Izdanje(ctx, "p-donja", izdanoPomocnika)
		if err != nil || izd.Izdanje.IzborNeprocitan != x.rezerve {
			t.Errorf("bez tablice %q: rezerve nepročitane %v, greška %v", x.tablica, izd.Izdanje.IzborNeprocitan, err)
		}
	}
}

// Kiša izdanja po međuslivu i kartica Jače oborine sa pragovima i porastom.
// Porast ide do vrha niza sa stranice Prognoze (296 cm nakon 96 h), a ne do
// nižeg vrha same dnevne prognoze (260 cm).
func TestKisaZaPomocnika(t *testing.T) {
	s := posluziteljPomocnika(t, bazaPomocnika(t))
	kraj, vrh := izdanoPomocnika.Add(48*time.Hour), izdanoPomocnika.Add(96*time.Hour)
	s.kisaSlivova = func(context.Context) ([]prognoza.StanjeSliva, map[string][]prognoza.DnevnaIzdana, error) {
		return []prognoza.StanjeSliva{{Sliv: "P1", Ima: true, ImaPalo72: true, ImaDolazi48: true, Palo24: 12, Palo72: 30, Dolazi48: 20, Razina: 1, Zasto: "palo",
				Ucestalost: "tri puta godišnje", Letve: []string{"p-donja"}, Poslije48: 3, ImaPoslije48: true,
				Pragovi: prognoza.PragoviKise{Dan1: [3]float64{10, 20, 30}, Dan3: [3]float64{25, 40, 60}, Godina: 30}},
				{Sliv: "P2"}},
			map[string][]prognoza.DnevnaIzdana{"p-donja": {{Dan: 0, Vrijednost: 200, Izdano: izdanoPomocnika.Unix() / 3600},
				{Dan: 2, Vrijednost: 260, Ciljni: kraj.Unix() / 3600}}}, nil
	}
	k, err := s.PrognozePomocnika().Kisa(context.Background(), time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if !k.Izdano.Equal(izdanoPomocnika) || k.Racun != "prognoza računa s kišom" || k.BezKise || len(k.Izdanja) != 1 ||
		k.Izdanja[0].Sliv != "P1" || k.Izdanja[0].Dani[-1] != 2.5 || k.Izdanja[0].Dani[1] != 4 {
		t.Errorf("kiša izdanja: %+v", k)
	}
	if len(k.Kartica) != 2 || k.Kartica[0].Prag72 != [3]float64{25, 40, 60} || k.Kartica[0].Godina != 30 ||
		*k.Kartica[0].Poslije48 != 3 || k.Kartica[1].Poslije48 != nil || k.Kartica[0].Oznaka != "pojačana kiša" ||
		len(k.Kartica[0].Porast) != 1 || !k.Kartica[0].Porast[0].Ima || k.Kartica[0].Porast[0].Cm != 96 ||
		!k.Kartica[0].Porast[0].Kad.Equal(vrh) || k.PorastIzdano.IsZero() {
		t.Errorf("kartica: %+v", k.Kartica)
	}
	if _, err := s.PrognozePomocnika().Kisa(context.Background(), izdanoPomocnika.Add(-time.Hour)); !errors.Is(err, pomocnik.ErrBezIzdanja) {
		t.Errorf("kiša prije prvog izdanja: %v", err)
	}
}

// Snijeg kao kartica: slivovi, uzbuna na vrhu i redak uzbune rijeke; bez
// izvora i kad se snijeg ne čita, greška
func TestSnijegZaPomocnika(t *testing.T) {
	ctx := context.Background()
	s := &Server{}
	if _, err := s.PrognozePomocnika().Snijeg(ctx); err == nil {
		t.Error("snijeg bez izvora")
	}
	sad := time.Date(2026, 3, 10, 9, 0, 0, 0, time.UTC)
	s.snijeg = izvorSnijegaZaTest(sad)
	sn, err := s.PrognozePomocnika().Snijeg(ctx)
	if err != nil || len(sn.Slivovi) != len(snijeg.Alpski) || sn.Uzbuna != nil || len(sn.UzbunaRijeke) != 0 {
		t.Errorf("snijeg: %+v, %v", sn, err)
	}
	s.snijeg.Tocke = func() ([]prognoza.OborinskaTocka, error) { return nil, errors.New("izmišljen kvar") }
	s.snijeg.Zaboravi()
	if _, err := s.PrognozePomocnika().Snijeg(ctx); err == nil || !strings.Contains(err.Error(), "izmišljen kvar") {
		t.Errorf("kvar snijega: %v", err)
	}

	slivovi := []snijeg.StanjeSliva{{Sliv: snijeg.Alpski[2], Ima: true, Dan: sad.Unix()/86400 - 1, Mm: 300, PunoZaDoba: true,
		Alarm: &snijeg.AlarmRijeke{Rijeka: "Dunav", Mm: 81, Topljenje: 53, Godina: 2}}}
	a := snijegAlpa(slivovi, sad)
	if !a.NaNaslovnoj || a.Uzbuna == nil || a.Uzbuna.Naslov != "Kiša i topljenje na puno snijega!" ||
		!strings.Contains(a.UzbunaRijeke["Dunav"], "53 mm") || a.Kasni != "" {
		t.Errorf("uzbuna: %+v", a)
	}
}

// Izbor na kartici: rezerve redom, pa vrh lanca; bez izbora prazno
func TestOpisIzbora(t *testing.T) {
	izbor := map[string]prognoza.Izbor{"dnevni:p-donja": {Opis: "dnevni iz rezerve"}, "vrh:p-donja": {Opis: "vrh po dnevnom"}}
	if got := opisIzbora(izbor, "p-donja", nil); !strings.HasSuffix(got, " vrh po dnevnom") || len(got) <= len(" vrh po dnevnom") {
		t.Errorf("opis izbora: %q", got)
	}
	if opisIzbora(izbor, "p-gornja", nil) != "" {
		t.Error("izbor druge letve")
	}
}

// Led za pomoćnika je isto što i stranica Prognoze › Led: bez izvora
// poruka i zadane postavke, s izvorom stanja postaja
func TestLedZaPomocnika(t *testing.T) {
	ctx := context.Background()
	s := &Server{}
	l, err := s.PrognozePomocnika().Led(ctx)
	if err != nil || len(l.Stanja) != 0 || !strings.Contains(l.Poruka, "čeka prvo preuzimanje temperatura") || l.Postavke.PragUzbune != 100 {
		t.Errorf("bez izvora: %+v, %v", l, err)
	}
	p := led.ZadanePostavke()
	p.PragMotrenja = 25
	s.SetLed(izvorLedaProba(p))
	l, err = s.PrognozePomocnika().Led(ctx)
	if err != nil || l.Poruka != "" || len(l.Stanja) != len(p.Postaje) || l.Postavke.PragMotrenja != 25 ||
		l.Opazanja["batina"] != "U ovoj sezoni led na letvi nije upisan." || l.Opazanja["mohacs"] != "" || l.Opazanja["vukovar"] != "" {
		t.Fatalf("s izvorom: %+v, %v", l, err)
	}
	if b := l.Stanja[2]; b.Postaja.Kod != "batina" || !b.Ima || b.FDD != 54 {
		t.Errorf("Batina: %+v", b)
	}
}

// Razlog bez prognoze piše se bez imena letve na početku, velikim slovom;
// razlog koji ne počinje imenom ostaje kakav jest.
func TestBezImena(t *testing.T) {
	for _, c := range []struct{ zasto, ime, hoce string }{
		{"Letva Probna: ulaz kasni", "Letva Probna", "Ulaz kasni"},
		{"ulaz kasni", "Letva Probna", "ulaz kasni"},
		{"Letva Probna: ", "Letva Probna", "Letva Probna: "},
		{"Letva Probna: čeka gornju", "Letva Probna", "Čeka gornju"},
	} {
		if s := bezImena(c.zasto, c.ime); s != c.hoce {
			t.Errorf("bezImena(%q) = %q, hoće %q", c.zasto, s, c.hoce)
		}
	}
}

// redakKartice je redak opisa ispod imena kartice letve, kako ga piše
// stranica Prognoze, bez točke na početku
func redakKartice(t *testing.T, k LetvaPrognoze) string {
	t.Helper()
	html := stdhtml.UnescapeString(iscrtaj(t, "prognoze.html", PrognozePageData{
		CurrentUser: &models.User{FullName: "P"}, ActiveNav: "prognoze",
		Tablice: []TablicaPrognoza{{Naslov: "Probna", Letve: []LetvaPrognoze{k}}}}))
	i := strings.Index(html, `<div class="prog-opis">`)
	if i < 0 {
		t.Fatal("kartica nema opisa")
	}
	redak := html[i+len(`<div class="prog-opis">`):]
	redak = strings.Join(strings.Fields(redak[:strings.Index(redak, "</div>")]), " ")
	return strings.TrimPrefix(redak, "· ")
}

// razlogRetka je razlog pomoćnika koji odgovara retku kartice
func razlogRetka(redak string) string {
	switch {
	case strings.HasPrefix(redak, "računa se"):
		return ""
	case strings.HasPrefix(redak, "vrh lanca; u ovom izdanju dalje od mjerenja ide po tuđoj prognozi"):
		return pomocnik.BezRacunaTudiVrh
	case strings.HasPrefix(redak, "vrh lanca;"):
		return pomocnik.BezRacunaVrhModela
	case strings.HasPrefix(redak, "dnevni model:"):
		return pomocnik.BezRacunaDnevni
	case redak == "ulaz dnevne prognoze":
		return pomocnik.BezRacunaUlaz
	case redak == "mjerenje, u model ne ulazi":
		return pomocnik.BezRacunaPregledna
	case redak == "vrh lanca, uzvodno nemamo ništa":
		return pomocnik.BezRacunaVrh
	}
	return "" // prenesena prognoza
}

// Razlog zašto lanac letvu ne računa za pomoćnika je ono što piše redak
// kartice na stranici: ulaz, pregledna, vrh, cilj dnevnog modela, vrh koji
// dalje ide po modelu i prenesena prognoza. Letve x-vrh i x-gornja su
// izmišljene.
func TestBezRacunaKaoKartica(t *testing.T) {
	ulaz, pregledna, cilj := prognoza.DnevniUlazi()[0], prognoza.PregledneLetve[0], prognoza.CiljeviDnevnog()[0].Letva
	prenesena := map[string]prognoza.Izbor{"preneseno:" + pregledna: {Inacica: 1, Opis: "x-gornja|4|3|0"},
		"preneseno:" + ulaz: {Inacica: 1, Opis: "x-gornja|4|3|0"}}
	vrh := func(i int) map[string]prognoza.Izbor { return map[string]prognoza.Izbor{"vrh:x-vrh": {Inacica: i}} }
	for _, c := range []struct {
		l     PregledLetve
		izbor map[string]prognoza.Izbor
		zeli  string
	}{
		{PregledLetve{Letva: ulaz}, nil, pomocnik.BezRacunaUlaz},
		{PregledLetve{Letva: pregledna}, nil, pomocnik.BezRacunaPregledna},
		{PregledLetve{Letva: "x-vrh"}, nil, pomocnik.BezRacunaVrh},
		{PregledLetve{Letva: pregledna, Racuna: "vodostaj"}, nil, ""},
		{PregledLetve{Letva: ulaz, UlazLanca: true}, nil, pomocnik.BezRacunaVrh},
		{PregledLetve{Letva: cilj}, nil, pomocnik.BezRacunaDnevni},
		{PregledLetve{Letva: "x-vrh"}, vrh(1), pomocnik.BezRacunaVrhModela},
		{PregledLetve{Letva: "x-vrh", Racuna: "vodostaj"}, vrh(2), pomocnik.BezRacunaTudiVrh},
		{PregledLetve{Letva: "x-vrh"}, vrh(3), pomocnik.BezRacunaVrhModela},
		{PregledLetve{Letva: "x-vrh", Racuna: "vodostaj"}, vrh(1), ""},
		{PregledLetve{Letva: pregledna}, prenesena, ""},
		{PregledLetve{Letva: ulaz, UlazLanca: true}, prenesena, ""},
	} {
		k := oznakeKartice(c.l, dnevniOpis(c.l.Letva, nil, nil))
		oznaciIzborom(&k, c.izbor, nil)
		redak := redakKartice(t, k)
		got := bezRacuna(c.l, c.izbor, nil, dnevniOpis(c.l.Letva, nil, nil))
		if got != c.zeli || got != razlogRetka(redak) {
			t.Errorf("%s %v: %q, želim %q, kartica piše %q", c.l.Letva, c.izbor, got, c.zeli, redak)
		}
	}
}

// Letva koja je u izdanju samo sa satom izdanja dobiva razlog kroz izdanje
// pomoćnika, kao kartica: vrh lanca. Letva x-vrh je izmišljena.
func TestBezRacunaKrozIzdanje(t *testing.T) {
	put := bazaPomocnika(t)
	db, err := prognoza.Otvori(put)
	if err != nil {
		t.Fatal(err)
	}
	sat := izdanoPomocnika.Unix() / 3600
	if err := prognoza.SpremiIzdane(db, []prognoza.Izdana{{Letva: "x-vrh", Velicina: "vodostaj", Izdano: sat, Ciljni: sat,
		Vrijednost: 120, Dolje: 120, Gore: 120, Model: prognoza.ModelLanac}}); err != nil {
		t.Fatal(err)
	}
	db.Close()
	p := posluziteljPomocnika(t, put).PrognozePomocnika()
	izd, err := p.Izdanje(context.Background(), "x-vrh", time.Time{})
	if err != nil || !izd.UIzdanju || izd.BezRacuna != pomocnik.BezRacunaVrh {
		t.Errorf("x-vrh: %v, u izdanju %v, razlog %q", err, izd.UIzdanju, izd.BezRacuna)
	}
	if izd, err := p.Izdanje(context.Background(), "p-donja", time.Time{}); err != nil || izd.BezRacuna != "" {
		t.Errorf("p-donja: %v, razlog %q", err, izd.BezRacuna)
	}
}
