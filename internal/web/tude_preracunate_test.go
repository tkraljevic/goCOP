package web

import (
	"context"
	"database/sql"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/prognoza"
	"gocop/internal/repository"
	"gocop/internal/service"
	"gocop/internal/xlsxw"
)

// obalaProbe su dvije izmišljene letve jedna nasuprot drugoj: naša Primjerovo
// (s-donja), za koju imamo prognozu, i strana Primjerova Palanka (s-preko).
// Brojevi su izmišljeni.
type obalaProbe struct {
	*rijekaSKvarom
	put string // baza prognoza
}

// jutroNovog je 7 h dana kad je izdano satNovog, sat u kojem služba uz svoje
// izdanje navodi izmjereni vodostaj.
var jutroNovog = satNovog - 12

func novaObala(t *testing.T) *obalaProbe {
	t.Helper()
	parovi := prognoza.ParoviObala
	t.Cleanup(func() { prognoza.ParoviObala = parovi })
	prognoza.ParoviObala = [][2]string{{"s-donja", "s-preko"}}
	o := &obalaProbe{rijekaSKvarom: novaRijekaSKvarom(t), put: bazaPrognozaIzmisljena(t, satNovog)}
	rec := ledger.New(o.baza, "test")
	repo := repository.NewStationRepository(o.baza, rec)
	for kod, ime := range map[string]string{"s-donja": "Primjerovo", "s-preko": "Primjerova Palanka (Srbija)"} {
		st := models.Station{ID: uuid.New(), Code: kod, Name: ime, Watercourse: "Primjerica", WatercourseCode: "primjerica"}
		if err := repo.CreateStation(context.Background(), &st); err != nil {
			t.Fatal(err)
		}
		o.postaje[kod] = st
	}
	o.h = rukovateljBaze(t, o.put)
	o.h.stations = service.NewStationService(repo, service.NewSectionService(repository.NewSectionRepository(o.baza, rec), service.NewSSEBroker()), service.NewSSEBroker())
	o.h.readings = service.NewReadingService(o.ocitanja, repo, nil, nil, nil)
	o.h.SetSito(func() SitoOcitanja { return o.sito })
	return o
}

// tuda upisuje prognozu s izmjerenim vodostajem ujutro na dan izdanja satNovog.
func (o *obalaProbe) tuda(izvor, letva string, izdano int64, jutro float64, cm ...float64) {
	o.t.Helper()
	_, ciljevi := daniPregleda(satOdEpohe(satNovog))
	upisiTudu(o.t, o.put, izvor, letva, izdano, append([]int64{jutroNovog}, ciljevi...), append([]float64{jutro}, cm...)...)
}

// naGrafu su tuđe prognoze letve s-donja na grafu, uz zadnje izdanje.
func (o *obalaProbe) naGrafu() []TudaPrognoza {
	o.t.Helper()
	p := o.h.PrikazZaLetvu(context.Background(), "s-donja", "vodostaj")
	if p == nil || p.TudeNeProcitane != "" {
		o.t.Fatalf("prognoza za graf: %+v", p)
	}
	return p.Tude
}

// vrijednosti su vrijednosti točaka redom.
func vrijednosti(t TudaPrognoza) []float64 {
	var out []float64
	for _, q := range t.Tocke {
		out = append(out, q.Vrijednost)
	}
	return out
}

// obalaSaSrpskom ima naš vodostaj 120 cm i srpsku prognozu za letvu preko puta,
// na kojoj je ujutro bilo 50 cm: pomak je +70.
func obalaSaSrpskom(t *testing.T) *obalaProbe {
	t.Helper()
	o := novaObala(t)
	o.satno("s-donja", satOdEpohe(satNovog-40), satOdEpohe(satNovog), mirno(120))
	o.tuda(prognoza.PodrijetloHidmet, "s-preko", satNovog-7, 50, 55, 63.4)
	return o
}

// Naša letva bez srpske prognoze pokazuje onu za letvu preko puta, pomaknutu na
// naš izmjereni vodostaj. Tablica i graf imaju iste brojeve.
func TestPreracunataIstaNaGrafuIUTablici(t *testing.T) {
	o := obalaSaSrpskom(t)
	tude := o.naGrafu()
	if len(tude) != 1 || tude[0].Klasa != "rs" || tude[0].Za != "Primjerovu Palanku" || !slices.Equal(vrijednosti(tude[0]), []float64{125, 133.4}) {
		t.Fatalf("na grafu: %+v", tude)
	}
	naGrafu := map[string]string{}
	for _, q := range tude[0].Tocke {
		naGrafu["rs "+q.Kad.String()] = cmPrognoze(q.Vrijednost)
	}
	_, ciljevi := daniPregleda(satOdEpohe(satNovog))
	if uTablici := tudeUTablici(o.h, "s-donja", ciljevi); !maps.Equal(naGrafu, uTablici) {
		t.Errorf("na grafu %v\nu tablici %v", naGrafu, uTablici)
	}
}

// Uz preračunatu prognozu na kartici i ispod grafa piše za koju je letvu izdana.
func TestUzPreracunatuPiseZaKojuJeLetvu(t *testing.T) {
	o := obalaSaSrpskom(t)
	data := podaciRanijeg(o.h, 0)
	data.CurrentUser = &models.User{FullName: "Iva Ivić"}
	html := iscrtaj(t, "prognoze.html", data)
	for _, zeli := range []string{`za isti termin, za Primjerovu Palanku, preračunato">RS 125</div>`, `<p class="prog-preracunato prog-tuda-rs">RS: za Primjerovu Palanku, preračunato</p>`} {
		if strings.Count(html, zeli) != 1 {
			t.Errorf("na kartici nema jednom %q", zeli)
		}
	}
	p := o.h.PrikazZaLetvu(context.Background(), "s-donja", "vodostaj")
	c := crtajNizSPrognozom(nizOcitanja(p.Izdano, 24), "vodostaj", nil, nil, p)
	if g := c.Odabir.Prognoze; len(g) != 2 || g[0].Izdana != "izdana 9. 10. u 19 h" || g[1].Naziv != "srpska" ||
		strings.ReplaceAll(g[1].Izdana, "\u00a0", " ") != "za Primjerovu Palanku, preračunato · izdana 9. 10. u 12 h" {
		t.Errorf("gumbi ispod grafa: %+v", g)
	}
}

// Pomak se računa iz mjerenja u istom satu ili najbližeg unutar 3 h. Procjena i
// uređaj u kvaru ne vrijede, a bez mjerenja preračuna nema.
func TestPomakPreracunateIzMjerenja(t *testing.T) {
	jutro := satOdEpohe(jutroNovog)
	const automatski, rucno = models.ReadingSourceImport, models.ReadingSourceManual
	for ime, k := range map[string]struct {
		upisi func(*obalaProbe)
		pomak float64 // 0: preračuna nema
	}{
		"bez mjerenja":             {func(*obalaProbe) {}, 0},
		"u istom satu":             {func(o *obalaProbe) { o.upisi("s-donja", jutro, 120, automatski) }, 70},
		"tri sata prije":           {func(o *obalaProbe) { o.upisi("s-donja", jutro.Add(-3*time.Hour), 115, automatski) }, 65},
		"dva sata poslije":         {func(o *obalaProbe) { o.upisi("s-donja", jutro.Add(2*time.Hour), 90, rucno) }, 40},
		"više od tri sata prije":   {func(o *obalaProbe) { o.upisi("s-donja", jutro.Add(-181*time.Minute), 115, automatski) }, 0},
		"više od tri sata poslije": {func(o *obalaProbe) { o.upisi("s-donja", jutro.Add(181*time.Minute), 115, automatski) }, 0},
		"vrijedi najbliže": {func(o *obalaProbe) {
			o.upisi("s-donja", jutro.Add(-2*time.Hour), 100, automatski)
			o.upisi("s-donja", jutro.Add(time.Hour), 110, automatski)
			o.upisi("s-donja", jutro.Add(3*time.Hour), 130, automatski)
		}, 60},
		"procjena ne vrijedi": {func(o *obalaProbe) {
			cm := 120
			if err := o.ocitanja.Create(context.Background(), &models.Reading{StationID: o.postaje["s-donja"].ID.String(),
				MeasuredAt: jutro, LevelCm: &cm, Source: rucno, VrstaBiljeske: models.BiljeskaProcjena}); err != nil {
				o.t.Fatal(err)
			}
		}, 0},
		"uređaj u kvaru": {func(o *obalaProbe) {
			o.satno("s-donja", jutro.Add(-30*time.Hour), jutro.Add(12*time.Hour), mirno(690))
			o.kvar(jutro.Add(-31 * time.Hour))
		}, 0},
		"kvar počeo dva sata prije": {func(o *obalaProbe) {
			o.satno("s-donja", jutro.Add(-30*time.Hour), jutro.Add(-2*time.Hour), mirno(118))
			o.satno("s-donja", jutro.Add(-time.Hour), jutro.Add(12*time.Hour), mirno(690))
			o.kvar(jutro.Add(-time.Hour))
		}, 68},
	} {
		t.Run(ime, func(t *testing.T) {
			o := novaObala(t)
			o.t = t
			k.upisi(o)
			o.tuda(prognoza.PodrijetloHidmet, "s-preko", satNovog-7, 50, 55, 60)
			tude := o.naGrafu()
			if k.pomak == 0 {
				if len(tude) != 0 || len(tudeUTablici(o.h, "s-donja", make([]int64, 6))) != 0 {
					t.Fatalf("preračun bez valjanog mjerenja: %+v", tude)
				}
				return
			}
			if len(tude) != 1 || !slices.Equal(vrijednosti(tude[0]), []float64{55 + k.pomak, 60 + k.pomak}) {
				t.Errorf("na grafu %+v, želim pomak %v", tude, k.pomak)
			}
		})
	}
}

// kvar označava mjerni uređaj naše letve neispravnim od zadanog trenutka.
func (o *obalaProbe) kvar(od time.Time) {
	o.t.Helper()
	k := models.KvarUredjaja{Letva: "s-donja", Od: od, Oznacio: "Ana Anić", Razlog: "krivo javlja"}
	if err := repository.NewKvarUredjajaRepository(o.baza, ledger.New(o.baza, "test")).Oznaci(context.Background(), &k, time.Now()); err != nil {
		o.t.Fatal(err)
	}
}

// Kad služba izdaje prognozu baš za našu letvu, stoji samo ona, i kad je iz
// starijeg izdanja. Kad je nema, uzima se preračunata s letve preko puta.
func TestIzravnaPrognozaImaPrednost(t *testing.T) {
	for ime, k := range map[string]struct {
		izravna int64 // sat izdanja izravne, 0 kad je nema
		cm      []float64
		za      string
	}{
		"izravna postoji":           {satNovog - 10, []float64{131, 140}, ""},
		"izravna iz jučerašnjeg":    {satNovog - 34, []float64{131, 140}, ""},
		"izravna nedostaje":         {0, []float64{125, 130}, "Primjerovu Palanku"},
		"izravna starija od 2 dana": {satNovog - 50, []float64{125, 130}, "Primjerovu Palanku"},
	} {
		t.Run(ime, func(t *testing.T) {
			o := novaObala(t)
			o.upisi("s-donja", satOdEpohe(jutroNovog), 120, models.ReadingSourceImport)
			o.tuda(prognoza.Podrijetlo, "s-preko", satNovog-10, 50, 55, 60)
			if k.izravna != 0 {
				_, ciljevi := daniPregleda(satOdEpohe(satNovog))
				upisiTudu(t, o.put, prognoza.Podrijetlo, "s-donja", k.izravna, ciljevi, 131, 140)
			}
			tude := o.naGrafu()
			if len(tude) != 1 || tude[0].Klasa != "hu" || tude[0].Za != k.za || !slices.Equal(vrijednosti(tude[0]), k.cm) {
				t.Errorf("na grafu %+v, želim %v za %q", tude, k.cm, k.za)
			}
			for _, l := range podaciRanijeg(o.h, 0).Letve {
				if l.Kod == "s-donja" && (len(l.Preracunate()) != 0) != (k.za != "") {
					t.Errorf("napomena na kartici: %v", l.Preracunate())
				}
			}
		})
	}
}

// Ranije izdanje računa pomak iz mjerenja do svog sata i uz tuđu prognozu koju
// je izdavač tada imao. Zadnje izdanje uzima i mjerenje koje je stiglo poslije.
func TestPreracunataUzRanijeIzdanje(t *testing.T) {
	o := novaObala(t)
	jutro := satOdEpohe(satNovog - 1)
	_, ciljevi := daniPregleda(satOdEpohe(satNovog))
	upisiTudu(t, o.put, prognoza.PodrijetloHidmet, "s-preko", satNovog, append([]int64{satNovog - 1}, ciljevi...), 50, 55)
	upisiTudu(t, o.put, prognoza.PodrijetloHidmet, "s-preko", satNovog+3, append([]int64{satNovog + 2}, ciljevi...), 500, 999)
	o.upisi("s-donja", jutro.Add(-2*time.Hour), 100, models.ReadingSourceImport)
	o.upisi("s-donja", jutro.Add(90*time.Minute), 180, models.ReadingSourceImport)
	p := o.h.prikazLetve(context.Background(), o.h.citacBaze().Na(satNovog), "s-donja", "vodostaj")
	if p == nil || len(p.Tude) != 1 || !p.Tude[0].Izdano.Equal(satOdEpohe(satNovog)) || p.Tude[0].Tocke[0].Vrijednost != 105 {
		t.Errorf("uz ranije izdanje: %+v", p)
	}
	if tude := o.naGrafu(); len(tude) != 1 || tude[0].Tocke[0].Vrijednost != 999-500+180 {
		t.Errorf("uz zadnje izdanje: %+v", tude)
	}
}

// Preračun dobivaju samo naše letve s letvom točno nasuprot, a Dalj i Vrbovka s
// one malo uzvodno. Moslavina nema nijednu dovoljno blizu.
func TestKojeLetveDobivajuPreracun(t *testing.T) {
	postaje := map[string]models.Station{}
	for kod, ime := range map[string]string{"batina": "Batina", "bezdan": "Bezdan (Srbija)", "ilok": "Ilok", "backa-palanka": "Bačka Palanka (Srbija)",
		"gorican": "Goričan", "letenye": "Letenye (Mađarska)", "terezino-polje": "Terezino Polje", "barcs": "Barcs (Mađarska)",
		"donji-miholjac": "Donji Miholjac", "dravaszabolcs": "Drávaszabolcs (Mađarska)", "komarom": "Komárom (Mađarska)", "komarno": "Komárno (Slovačka)",
		"dalj": "Dalj", "bogojevo": "Bogojevo (Srbija)", "vrbovka": "Vrbovka", "szentborbas": "Szentborbás (Mađarska)", "moslavina": "Moslavina"} {
		postaje[kod] = models.Station{Code: kod, Name: ime}
	}
	imena := map[string]string{}
	for _, kod := range naseZaPreracun(postaje, "") {
		druga, _ := letvaZaPreracun(kod)
		imena[kod] = preracunato(zaLetvu(imeLetve(postaje, druga)))
	}
	if zeli := map[string]string{"batina": "za Bezdan, preračunato", "ilok": "za Bačku Palanku, preračunato", "gorican": "za Letenye, preračunato",
		"terezino-polje": "za Barcs, preračunato", "donji-miholjac": "za Drávaszabolcs, preračunato",
		"dalj": "za Bogojevo, preračunato", "vrbovka": "za Szentborbás, preračunato"}; !maps.Equal(imena, zeli) {
		t.Errorf("preračun imaju %v\nželim %v", imena, zeli)
	}
	if jedna := naseZaPreracun(postaje, "ilok"); !slices.Equal(jedna, []string{"ilok"}) {
		t.Errorf("samo za Ilok: %v", jedna)
	}
}

// Dalj i Vrbovka uzimaju prognozu za letvu malo uzvodno. U račun naše prognoze
// te letve ne ulaze, pa ih među parovima obala nema.
func TestUzvodneLetveSamoZaPrikaz(t *testing.T) {
	if zeli := map[string]string{"dalj": "bogojevo", "vrbovka": "szentborbas"}; !maps.Equal(uzvodneZaPrikaz, zeli) {
		t.Errorf("uzvodne letve za prikaz: %v", uzvodneZaPrikaz)
	}
	for nasa, uzvodna := range uzvodneZaPrikaz {
		for _, kod := range []string{nasa, uzvodna} {
			if druga, ima := prognoza.DrugaObala(kod); ima {
				t.Errorf("%s ima par %s u računu naše prognoze", kod, druga)
			}
		}
	}
}

// Prognoza za uzvodnu letvu, mađarska i srpska, preračunava se po istim
// pravilima kao ona s druge obale i nosi istu oznaku, na grafu i na kartici.
// Izravna ima prednost, a bez našeg mjerenja preračuna nema.
func TestPreracunataSUzvodneLetve(t *testing.T) {
	uzvodne := uzvodneZaPrikaz
	t.Cleanup(func() { uzvodneZaPrikaz = uzvodne })
	for ime, k := range map[string]struct {
		izvor, oznaka    string
		mjereno, izravna bool
		cm               []float64
	}{
		"srpska":               {prognoza.PodrijetloHidmet, "RS", true, false, []float64{125, 130}},
		"mađarska":             {prognoza.Podrijetlo, "HU", true, false, []float64{125, 130}},
		"bez mjerenja":         {prognoza.PodrijetloHidmet, "RS", false, false, nil},
		"izravna ima prednost": {prognoza.Podrijetlo, "HU", true, true, []float64{131, 140}},
	} {
		t.Run(ime, func(t *testing.T) {
			o := novaObala(t)
			prognoza.ParoviObala, uzvodneZaPrikaz = nil, map[string]string{"s-donja": "s-preko"}
			if k.mjereno {
				o.upisi("s-donja", satOdEpohe(jutroNovog), 120, models.ReadingSourceImport)
			}
			o.tuda(k.izvor, "s-preko", satNovog-7, 50, 55, 60)
			if k.izravna {
				_, ciljevi := daniPregleda(satOdEpohe(satNovog))
				upisiTudu(t, o.put, k.izvor, "s-donja", satNovog-7, ciljevi, 131, 140)
			}
			var cm []float64
			za := ""
			for _, p := range o.naGrafu() {
				cm, za = append(cm, vrijednosti(p)...), p.Za
			}
			preracunata := k.cm != nil && !k.izravna
			if !slices.Equal(cm, k.cm) || (za == "Primjerovu Palanku") != preracunata {
				t.Errorf("na grafu %v za %q, želim %v", cm, za, k.cm)
			}
			napomena := k.oznaka + ": za Primjerovu Palanku, preračunato</p>"
			data := podaciRanijeg(o.h, 0)
			data.CurrentUser = &models.User{FullName: "Iva Ivić"}
			if strings.Contains(iscrtaj(t, "prognoze.html", data), napomena) != preracunata {
				t.Errorf("napomena na kartici treba: %v", preracunata)
			}
		})
	}
}

// Strana letva ne dobiva našu stranu preračunatu, ni kad je za nju prognoza
// prestala stizati.
func TestStranaLetvaNemaPreracuna(t *testing.T) {
	o := novaObala(t)
	o.satno("s-preko", satOdEpohe(satNovog-20), satOdEpohe(satNovog), mirno(50))
	o.tuda(prognoza.Podrijetlo, "s-donja", satNovog-10, 120, 125)
	tude, _ := o.h.citajTude(context.Background(), o.h.citacBaze(), satOdEpohe(satNovog), tudiIzvori, o.h.postaje(context.Background()), "")
	if hu := tude[prognoza.Podrijetlo]; len(hu) != 1 || len(hu["s-donja"]) != 1 {
		t.Errorf("mađarske prognoze: %+v", hu)
	}
}

// U izvoz, u usporedbu u sažetku, pomoćniku i u bazu preračunata ne ide.
func TestPreracunataNijeIzvornaPrognoza(t *testing.T) {
	o := novaObala(t)
	o.upisi("s-donja", satOdEpohe(jutroNovog), 120, models.ReadingSourceImport)
	o.tuda(prognoza.Podrijetlo, "s-preko", satNovog-10, 50, 55, 60)
	prije := redakaTudih(t, o.put)
	data := podaciRanijeg(o.h, 0)
	i := slices.IndexFunc(data.Letve, func(l LetvaPrognoze) bool { return l.Kod == "s-donja" })
	if i < 0 || len(data.Letve[i].Preracunate()) != 1 {
		t.Fatalf("proba ne vrijedi: na kartici nema preračunate: %+v", data.Letve)
	}
	if p := postajaIzLetve(data.Letve[i]); slices.ContainsFunc(p.HU, func(v *float64) bool { return v != nil }) {
		t.Errorf("preračunata je u sažetku: %v", p.HU)
	}
	k := &xlsxw.Knjiga{}
	listPrognoze(k, ZaglavljeIzvoza{}, data, TablicaPrognoza{Naslov: "Primjerica", Letve: data.Letve[i : i+1]})
	if list := tekstKnjige(t, k); strings.Contains(list, ">HU<") || !strings.Contains(list, "Primjerovo") {
		t.Error("preračunata je u izvozu, ili letve u njemu nema")
	}
	s := posluziteljPomocnika(t, o.put)
	if tude, err := s.PrognozePomocnika().Tude(context.Background(), "s-donja", satOdEpohe(satNovog)); err != nil || len(tude) != 0 {
		t.Errorf("pomoćnik za našu letvu: %+v, %v", tude, err)
	}
	if poslije := redakaTudih(t, o.put); poslije != prije {
		t.Errorf("u bazi je bilo %d tuđih vrijednosti, a sada ih je %d", prije, poslije)
	}
}

func redakaTudih(t *testing.T, put string) int {
	t.Helper()
	db, err := sql.Open("sqlite", put)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var n int
	if err := db.QueryRow(`SELECT count(*) FROM tude`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// Bez izmjerenog vodostaja službe uz izdanje, uz sidro drugog izdanja i bez
// očitanja preračuna nema.
func TestPreracunaNemaBezPodataka(t *testing.T) {
	o := novaObala(t)
	o.upisi("s-donja", satOdEpohe(jutroNovog), 120, models.ReadingSourceImport)
	_, ciljevi := daniPregleda(satOdEpohe(satNovog))
	upisiTudu(t, o.put, prognoza.PodrijetloHidmet, "s-preko", satNovog-7, ciljevi, 55, 60)
	if tude := o.naGrafu(); len(tude) != 0 {
		t.Errorf("preračun bez izmjerenog vodostaja službe: %+v", tude)
	}
	druge := map[int64]TudaVrijednost{ciljevi[0]: {Cm: 55, Izdano: satNovog - 7}}
	if p := pomaknute(druge, SidroTude{Cm: 50, Izdano: satNovog - 31}, 120, "Primjerovu Palanku"); p != nil {
		t.Errorf("sidro drugog izdanja: %+v", p)
	}
	bez := &PrognozeHandler{}
	if _, ima := bez.izmjerenoOko(context.Background(), o.postaje["s-donja"], jutroNovog, time.Now()); ima {
		t.Error("izmjereno bez očitanja")
	}
	if s, err := (*CitacPrognoza)(nil).SidraTudih(prognoza.PodrijetloHidmet, time.Now()); err != nil || len(s) != 0 {
		t.Errorf("sidra bez baze: %v, %v", s, err)
	}
}

// Kad se očitanja ne daju pročitati, preračuna nema, a uzrok je u dnevniku. Kad
// se ne da pročitati baza tuđih prognoza, greška se vraća.
func TestPreracunKadSeBazaNeCita(t *testing.T) {
	o := obalaSaSrpskom(t)
	dnevnik := hvatajDnevnik(t)
	_ = o.baza.Close()
	if tude := o.naGrafu(); len(tude) != 0 {
		t.Errorf("preračun bez čitljivih očitanja: %+v", tude)
	}
	if _, ima := o.h.izmjerenoOko(context.Background(), o.postaje["s-donja"], jutroNovog, time.Now()); ima || !strings.Contains(dnevnik.String(), "za preračun tuđe prognoze") {
		t.Errorf("uzrok nije u dnevniku: %q", dnevnik.String())
	}
	c, err := OtvoriPrognoze(filepath.Clean(o.put))
	if err != nil {
		t.Fatal(err)
	}
	c.Close()
	if err := o.h.dodajPreracunate(context.Background(), c, satOdEpohe(satNovog), prognoza.PodrijetloHidmet,
		map[string]map[int64]TudaVrijednost{"s-preko": {satNovog: {Cm: 55}}}, o.postaje, ""); err == nil {
		t.Error("greška čitanja tuđe baze se ne vraća")
	}
}
