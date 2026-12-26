package repository

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"reflect"
	"slices"
	"testing"
	"time"

	"gocop/internal/ledger"
	"gocop/internal/models"
)

// ---- pomoćnici: objavljena prijava na više računala ----

const probnaPrijava = "prijava-dva-racunala"

// racunalaSPrijavom su računala koja već imaju istu objavljenu prijavu
func racunalaSPrijavom(t *testing.T, imena ...string) []*cvor {
	t.Helper()
	predlozak := noviCvor(t, "predlozak")
	var out []*cvor
	for _, ime := range imena {
		out = append(out, kopijaCvora(t, predlozak, ime))
	}
	nuzno(t, NewPrijavaRepository(out[0].db, out[0].rec).Save(ctxRaz, objavljenaPrijava(probnaPrijava, 7, time.Date(2026, 3, 4, 9, 0, 0, 0, models.Zagreb))))
	for _, c := range out[1:] {
		posalji(t, out[0], c)
	}
	return out
}

func prijavaNa(t *testing.T, c *cvor) *models.PrijavaSTerena {
	t.Helper()
	p, err := NewPrijavaRepository(c.db, c.rec).Get(ctxRaz, probnaPrijava)
	nuzno(t, err)
	if p == nil {
		t.Fatalf("na računalu %s nema prijave", c.ime)
	}
	return p
}

func upisiKlasu(t *testing.T, c *cvor, klasa string) {
	t.Helper()
	p := prijavaNa(t, c)
	kad := time.Now()
	p.Klasa, p.Urbroj, p.PrimljenoAt = klasa, "ur-"+klasa, &kad
	nuzno(t, NewPrijavaRepository(c.db, c.rec).Urudzbiraj(ctxRaz, p, nil, ""))
}

func oznaciRijesenom(t *testing.T, c *cvor, tko string) {
	t.Helper()
	p := prijavaNa(t, c)
	kad := time.Now()
	p.Status, p.RijesioID, p.Rijesio, p.RijesenoAt = models.PrijavaRijesena, tko, "Osoba "+tko, &kad
	nuzno(t, NewPrijavaRepository(c.db, c.rec).Rijesi(ctxRaz, p))
}

func ponovnoOtvori(t *testing.T, c *cvor) {
	t.Helper()
	p := prijavaNa(t, c)
	p.Status, p.RijesioID, p.Rijesio, p.RijesenoAt = models.PrijavaObjavljena, "", "", nil
	nuzno(t, NewPrijavaRepository(c.db, c.rec).Rijesi(ctxRaz, p))
}

// stanjePrijave je urudžba i rješenje prijave na računalu u jednom retku
func stanjePrijave(p *models.PrijavaSTerena) string {
	return fmt.Sprintf("%s|%s|%s|%s|%s", p.Klasa, p.Urbroj, p.Status, p.RijesioID, p.Rijesio)
}

// ocekujPrijavu traži stanje prijave sada i poslije ponovnog pokretanja
func ocekujPrijavu(t *testing.T, c *cvor, htio string) {
	t.Helper()
	if je := stanjePrijave(prijavaNa(t, c)); je != htio {
		t.Errorf("računalo %s: %s, htio %s", c.ime, je, htio)
	}
	_, err := ponovnoPokretanje(t, c)
	nuzno(t, err)
	if je := stanjePrijave(prijavaNa(t, c)); je != htio {
		t.Errorf("računalo %s poslije pokretanja: %s, htio %s", c.ime, je, htio)
	}
}

func svihVerzija(t *testing.T, c *cvor) int {
	t.Helper()
	return brojRedaka(t, c.db, `SELECT COUNT(*) FROM record_versions`)
}

// ---- testovi ----

// Klasa upisana na jednom i rješenje upisano na drugom računalu prije
// razmjene ostaju oboje, koja god izmjena bila kasnija i kojim god redom
// stigle, i poslije ponovnog pokretanja. Primanje ne piše u knjigu.
func TestKlasaIRjesenjeSDvaRacunalaOstaju(t *testing.T) {
	const htio = "325-01/26-01/1|ur-325-01/26-01/1|RIJESENA|r-1|Osoba r-1"
	for ime, izmjene := range map[string]func(t *testing.T, a, b *cvor){
		"klasa pa rješenje": func(t *testing.T, a, b *cvor) {
			upisiKlasu(t, a, "325-01/26-01/1")
			oznaciRijesenom(t, b, "r-1")
		},
		"rješenje pa klasa": func(t *testing.T, a, b *cvor) {
			oznaciRijesenom(t, b, "r-1")
			upisiKlasu(t, a, "325-01/26-01/1")
		},
	} {
		t.Run(ime, func(t *testing.T) {
			r := racunalaSPrijavom(t, "a", "b", "redom", "obrnuto")
			a, b, naRedom, naObrnuto := r[0], r[1], r[2], r[3]
			izmjene(t, a, b)
			posalji(t, a, b)
			posalji(t, b, a)
			sve, err := a.rec.Since(ctxRaz, "", 0)
			nuzno(t, err)
			for _, v := range sve {
				primi(t, naRedom, []ledger.Version{v})
			}
			slices.Reverse(sve)
			for _, v := range sve {
				primi(t, naObrnuto, []ledger.Version{v})
			}
			for _, c := range r {
				if n := svihVerzija(t, c); n != 3 {
					t.Errorf("računalo %s ima %d verzije, a upisane su 3", c.ime, n)
				}
				ocekujPrijavu(t, c, htio)
				if n := svihVerzija(t, c); n != 3 {
					t.Errorf("primanje je na računalu %s upisalo novu verziju", c.ime)
				}
			}
		})
	}
}

// Kad je prijava već spojena, zadnja svjesna izmjena vrijedi: ispravljena
// klasa i ponovno otvorena prijava ne vraćaju se na ono što je prije stiglo
func TestZadnjaSvjesnaIzmjenaPrijaveOstaje(t *testing.T) {
	for ime, s := range map[string]struct {
		izmjena func(t *testing.T, c *cvor)
		htio    string
	}{
		"ponovno otvorena":  {ponovnoOtvori, "k-1|ur-k-1|OBJAVLJENA||"},
		"ispravljena klasa": {func(t *testing.T, c *cvor) { upisiKlasu(t, c, "k-2") }, "k-2|ur-k-2|RIJESENA|r-1|Osoba r-1"},
		"obrisana klasa": {func(t *testing.T, c *cvor) {
			p := prijavaNa(t, c)
			p.Klasa, p.Urbroj, p.PrimljenoAt = "", "", nil
			nuzno(t, NewPrijavaRepository(c.db, c.rec).Urudzbiraj(ctxRaz, p, nil, ""))
		}, "||RIJESENA|r-1|Osoba r-1"},
	} {
		for _, klasaPrva := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s, klasa prva %v", ime, klasaPrva), func(t *testing.T) {
				r := racunalaSPrijavom(t, "a", "b", "treci")
				a, b, treci := r[0], r[1], r[2]
				if klasaPrva {
					upisiKlasu(t, a, "k-1")
					oznaciRijesenom(t, b, "r-1")
				} else {
					oznaciRijesenom(t, b, "r-1")
					upisiKlasu(t, a, "k-1")
				}
				posalji(t, a, b)
				s.izmjena(t, b)
				posalji(t, b, a)
				sve, err := b.rec.Since(ctxRaz, "", 0)
				nuzno(t, err)
				slices.Reverse(sve)
				for _, v := range sve {
					primi(t, treci, []ledger.Version{v})
				}
				for _, c := range r {
					ocekujPrijavu(t, c, s.htio)
				}
			})
		}
	}
}

// Nasumične izmjene i razmjene na tri računala: kad svi imaju sve, prijava je
// svugdje ista, a urudžba i rješenje su od zadnje osobe koja ih je mijenjala.
// Na računalu koje mijenja vrijedi upravo upisano, i poslije pokretanja.
func TestPrijavaNasumicnimRedomIstaJeSvugdje(t *testing.T) {
	for sjeme := uint64(1); sjeme <= 12; sjeme++ {
		t.Run(fmt.Sprint(sjeme), func(t *testing.T) {
			g := rand.New(rand.NewPCG(sjeme, 343))
			r := racunalaSPrijavom(t, "a", "b", "c", "svjeze")
			rade, svjeze := r[:3], r[3]
			urudzba, rjesenje := "|", "OBJAVLJENA||"
			for i := range 14 {
				c := rade[g.IntN(3)]
				switch n := g.IntN(5); {
				case n == 0:
					k := fmt.Sprintf("k-%d", i)
					upisiKlasu(t, c, k)
					urudzba = k + "|ur-" + k
				case n == 1 && prijavaNa(t, c).Rijesena():
					ponovnoOtvori(t, c)
					rjesenje = "OBJAVLJENA||"
				case n <= 2:
					tko := fmt.Sprintf("r-%d", i)
					oznaciRijesenom(t, c, tko)
					rjesenje = "RIJESENA|" + tko + "|Osoba " + tko
				default:
					drugi := rade[g.IntN(3)]
					if drugi != c {
						posaljiDio(t, g, c, drugi)
					}
					continue
				}
				ocekujPrijavu(t, c, stanjePrijave(prijavaNa(t, c)))
			}
			var sve []ledger.Version
			for _, c := range rade {
				vs, err := c.rec.Since(ctxRaz, "", 0)
				nuzno(t, err)
				sve = append(sve, vs...)
			}
			for _, c := range r {
				g.Shuffle(len(sve), func(i, j int) { sve[i], sve[j] = sve[j], sve[i] })
				for paket := range slices.Chunk(sve, 1+g.IntN(4)) {
					primi(t, c, paket)
				}
				ocekujPrijavu(t, c, urudzba+"|"+rjesenje)
			}
			if a, b := prijavaNa(t, rade[0]), prijavaNa(t, svjeze); !reflect.DeepEqual(a, b) {
				t.Errorf("prijava nije ista:\n%+v\n%+v", a, b)
			}
		})
	}
}

// posaljiDio šalje drugom računalu slučajan dio verzija, slučajnim redom
func posaljiDio(t *testing.T, g *rand.Rand, a, b *cvor) {
	t.Helper()
	vs, err := a.rec.Since(ctxRaz, "", 0)
	nuzno(t, err)
	g.Shuffle(len(vs), func(i, j int) { vs[i], vs[j] = vs[j], vs[i] })
	primi(t, b, vs[:1+g.IntN(len(vs))])
}

// Dok jedna osoba upisuje klasu, a druga na istom računalu rješava prijavu,
// ostaje oboje: svaki upis mijenja samo svoj dio
func TestIstodobnaIzmjenaPrijaveNaIstomRacunalu(t *testing.T) {
	a := racunalaSPrijavom(t, "a")[0]
	repo := NewPrijavaRepository(a.db, a.rec)
	klasa, rjesenje, kad := prijavaNa(t, a), prijavaNa(t, a), time.Now()
	klasa.Klasa, klasa.Urbroj, klasa.PrimljenoAt = "k-1", "ur-k-1", &kad
	rjesenje.Status, rjesenje.RijesioID, rjesenje.Rijesio, rjesenje.RijesenoAt = models.PrijavaRijesena, "r-1", "Osoba r-1", &kad
	stara := *klasa
	nuzno(t, repo.Rijesi(ctxRaz, rjesenje))
	nuzno(t, repo.Urudzbiraj(ctxRaz, klasa, nil, ""))
	ocekujPrijavu(t, a, "k-1|ur-k-1|RIJESENA|r-1|Osoba r-1")
	if !klasa.Rijesena() {
		t.Error("prijava vraćena pozivatelju nije riješena")
	}

	// i obratno: rješenje pročitano prije klase ne briše klasu
	stara.Klasa, stara.Urbroj, stara.PrimljenoAt = "", "", nil
	stara.Status, stara.RijesioID, stara.Rijesio, stara.RijesenoAt = models.PrijavaRijesena, "r-2", "Osoba r-2", &kad
	nuzno(t, repo.Rijesi(ctxRaz, &stara))
	ocekujPrijavu(t, a, "k-1|ur-k-1|RIJESENA|r-2|Osoba r-2")
}

// PDF s dopisanom klasom putuje zasebno. Kad je urudžba upisana na dva
// računala, vrijedi zadnja, a PDF je onaj na koji je dopisana ona; rješenje
// upisano poslije ne mijenja ni klasu ni PDF.
func TestPDFPrijaveNosiKlasuKojaVrijedi(t *testing.T) {
	bazaPrenesenih(t) // spremište sadržaja
	r := racunalaSPrijavom(t, "a", "b", "treci")
	for i, c := range r[:2] {
		p, kad := prijavaNa(t, c), time.Now()
		p.Klasa, p.PrimljenoAt = fmt.Sprintf("k-%d", i+1), &kad
		nuzno(t, NewPrijavaRepository(c.db, c.rec).Urudzbiraj(ctxRaz, p, fmt.Appendf(nil, "%%PDF-1.4 %s", p.Klasa), "PDF s "+p.Klasa))
	}
	oznaciRijesenom(t, r[0], "r-1")
	posalji(t, r[1], r[2])
	posalji(t, r[0], r[2])
	posalji(t, r[2], r[0])
	posalji(t, r[2], r[1])
	for _, c := range r {
		ocekujPrijavu(t, c, "k-2||RIJESENA|r-1|Osoba r-1")
		iz, err := NewPrijavaRepository(c.db, c.rec).Izvornik(ctxRaz, probnaPrijava)
		nuzno(t, err)
		if iz == nil || iz.Sazetak != "PDF s k-2" {
			t.Errorf("računalo %s: PDF %+v", c.ime, iz)
		}
	}
}

// Sažimanje knjige ne briše verzije iz kojih se prijava slaže
func TestSazimanjeCuvaSpojenuPrijavu(t *testing.T) {
	r := racunalaSPrijavom(t, "a", "b")
	upisiKlasu(t, r[0], "k-1")
	oznaciRijesenom(t, r[1], "r-1")
	posalji(t, r[0], r[1])
	ponovnoOtvori(t, r[1])
	upisiKlasu(t, r[1], "k-2")
	_, err := SazmiKnjigu(ctxRaz, r[1].db, r[1].rec, time.Now().Add(time.Hour))
	nuzno(t, err)
	ocekujPrijavu(t, r[1], "k-2|ur-k-2|OBJAVLJENA||")
}

// Dva računala s istom spojenom prijavom prije svoje izmjene upišu jednak
// zapis spajanja. Sažimanje ostavlja oba, jer se svaka izmjena oslanja na
// svoj: bez njega se ne zna što je osoba promijenila, pa bi se na računalu
// koje je povijest sažeo vratilo staro rješenje.
func TestSazimanjeCuvaJednakeZapiseSpajanja(t *testing.T) {
	for ime, s := range map[string]struct {
		izmjene func(t *testing.T, a, b, c *cvor)
		htio    string
	}{
		"riješena na trećem, klase na prva dva": {func(t *testing.T, a, b, c *cvor) {
			oznaciRijesenom(t, c, "r-2")
			upisiKlasu(t, a, "k-2")
			upisiKlasu(t, b, "k-3")
		}, "k-3|ur-k-3|RIJESENA|r-2|Osoba r-2"},
		"na jednom ponovno otvorena, na drugom nova klasa": {func(t *testing.T, a, b, _ *cvor) {
			ponovnoOtvori(t, a)
			upisiKlasu(t, b, "k-2")
		}, "k-2|ur-k-2|OBJAVLJENA||"},
	} {
		t.Run(ime, func(t *testing.T) {
			sNedovrsenima(t)
			r := racunalaSPrijavom(t, "a", "b", "c")
			a, b, c := r[0], r[1], r[2]
			upisiKlasu(t, a, "k-1")
			oznaciRijesenom(t, b, "r-1")
			posalji(t, a, b)
			posalji(t, b, a)
			s.izmjene(t, a, b, c)
			for range 2 {
				posalji(t, a, b)
				posalji(t, b, c)
				posalji(t, c, a)
			}
			for _, x := range r {
				ocekujPrijavu(t, x, s.htio)
			}
			prije := verzijaZapisa(t, a.db, EntityPrijave, probnaPrijava)
			_, err := SazmiKnjigu(ctxRaz, a.db, a.rec, time.Now().Add(time.Hour))
			nuzno(t, err)
			if n := verzijaZapisa(t, a.db, EntityPrijave, probnaPrijava); n != prije {
				t.Errorf("sažimanje je ostavilo %d od %d verzija prijave", n, prije)
			}
			ocekujPrijavu(t, a, s.htio)
		})
	}
}

// Računalo starijeg izdanja pokazuje zadnju verziju i iz nje piše cijelu
// prijavu. Klasu koju tako upiše, a za rješenje ne zna, novi program spoji.
func TestPrijavaSRacunalaStarijegIzdanja(t *testing.T) {
	r := racunalaSPrijavom(t, "a", "b", "staro")
	a, b, staro := r[0], r[1], r[2]
	oznaciRijesenom(t, a, "r-1")
	upisiKlasu(t, b, "k-1")
	posalji(t, a, staro)
	posalji(t, b, staro)
	zadnja, err := staro.rec.Latest(ctxRaz, EntityPrijave, probnaPrijava)
	nuzno(t, err)
	p := teret[models.PrijavaSTerena](t, zadnja.Payload)
	if p.Rijesena() {
		t.Fatal("zadnja verzija zna za rješenje, pa test ne ispituje ono što treba")
	}
	p.Klasa, p.UpdatedAt = "k-2", time.Now()
	_, err = staro.rec.RecordIn(ctxRaz, staro.db, zadnja.Channel, EntityPrijave, p.ID, p)
	nuzno(t, err)
	posalji(t, staro, a)
	ocekujPrijavu(t, a, "k-2|ur-k-1|RIJESENA|r-1|Osoba r-1")
}

// verzijaZaProbu je verzija prijave izgrađena bez baze
func verzijaZaProbu(t *testing.T, oznaka, zamijenila string, p *models.PrijavaSTerena) ledger.Version {
	t.Helper()
	sadrzaj, err := json.Marshal(p)
	nuzno(t, err)
	return ledger.Version{VersionID: oznaka, Supersedes: zamijenila, Entity: EntityPrijave, EntityID: p.ID, Payload: sadrzaj}
}

// Rubovi slaganja prijave iz povijesti, od najnovije verzije
func TestPrijavaNaPovrsiniRubovi(t *testing.T) {
	dan := time.Date(2026, 3, 4, 9, 0, 0, 0, models.Zagreb)
	p := func(minuta int, izmjena func(p *models.PrijavaSTerena)) *models.PrijavaSTerena {
		x := objavljenaPrijava(probnaPrijava, 7, dan)
		x.UpdatedAt = dan.Add(time.Duration(minuta) * time.Minute)
		izmjena(x)
		return x
	}
	nista := func(*models.PrijavaSTerena) {}
	klasa := func(x *models.PrijavaSTerena) { x.Klasa = "k-1" }
	rijesena := func(x *models.PrijavaSTerena) { x.Status, x.RijesioID, x.RijesenoAt = "ARHIVIRANA", "r-1", &dan }
	nacrt := func(x *models.PrijavaSTerena) {
		x.Status, x.ObjavljenoAt, x.Naslov = models.PrijavaNacrt, nil, "Stari nacrt"
	}
	v := func(oznaka, zamijenila string, p *models.PrijavaSTerena) ledger.Version {
		return verzijaZaProbu(t, oznaka, zamijenila, p)
	}
	obrisana, necitljiva := v("9", "1", p(9, nista)), v("9", "1", p(9, nista))
	obrisana.Archived, necitljiva.Payload = true, []byte(`{"id":7}`)

	for ime, s := range map[string]struct {
		povijest []ledger.Version
		oznaka   string // verzija koja je osnova
		htio     string // urudžba i rješenje; prazno kad sadržaj ostaje kakav jest
	}{
		"jedna verzija":                      {[]ledger.Version{v("1", "", p(1, klasa))}, "1", ""},
		"obrisana ostaje obrisana":           {[]ledger.Version{obrisana, v("1", "", p(1, klasa))}, "9", ""},
		"nečitljiva zadnja se javlja":        {[]ledger.Version{necitljiva, v("1", "", p(1, klasa))}, "9", ""},
		"nacrti: zadnji":                     {[]ledger.Version{v("2", "1", p(2, nacrt)), v("1", "", p(1, nacrt))}, "2", ""},
		"kasni nacrt ne skida objavu":        {[]ledger.Version{v("3", "1", p(3, nacrt)), v("2", "1", p(2, klasa)), v("1", "", p(1, nacrt))}, "2", ""},
		"prethodnica nije stigla":            {[]ledger.Version{v("3", "x", p(3, klasa)), v("2", "y", p(2, rijesena))}, "3", "k-1||ARHIVIRANA|r-1|"},
		"spojeno, a izvora klase nema":       {[]ledger.Version{v("3", "2", p(2, func(x *models.PrijavaSTerena) { klasa(x); rijesena(x) })), v("2", "1", p(2, rijesena)), v("1", "", p(1, nista))}, "3", ""},
		"spojeno prije starije ispravljenog": {[]ledger.Version{v("4", "3", p(2, klasa)), v("3", "1", p(3, func(x *models.PrijavaSTerena) { x.Klasa = "k-2" })), v("2", "1", p(2, klasa)), v("1", "", p(1, nista))}, "4", "k-2||OBJAVLJENA||"},
	} {
		je := prijavaNaPovrsini(s.povijest)
		if je.VersionID != s.oznaka {
			t.Errorf("%s: osnova %s, htio %s", ime, je.VersionID, s.oznaka)
		}
		if s.htio == "" {
			i := slices.IndexFunc(s.povijest, func(v ledger.Version) bool { return v.VersionID == s.oznaka })
			if string(je.Payload) != string(s.povijest[i].Payload) {
				t.Errorf("%s: sadržaj %s", ime, je.Payload)
			}
		} else if x := teret[models.PrijavaSTerena](t, je.Payload); stanjePrijave(x) != s.htio {
			t.Errorf("%s: %s, htio %s", ime, stanjePrijave(x), s.htio)
		}
	}
}

// Izmjena objavljene prijave koja se ne da upisati ne ostavlja ništa: ni
// zapis spajanja u knjizi ni pola izmjene na površini
func TestIzmjenaObjavljenePrijaveKojaSeNeUpise(t *testing.T) {
	r := racunalaSPrijavom(t, "a", "b")
	a := r[0]
	upisiKlasu(t, a, "k-1")
	oznaciRijesenom(t, r[1], "r-1")
	posalji(t, r[1], a)
	repo := NewPrijavaRepository(a.db, a.rec)
	prije, verzija := stanjePrijave(prijavaNa(t, a)), svihVerzija(t, a)
	for _, okidac := range []string{
		`BEFORE UPDATE ON prijave`,
		`BEFORE UPDATE OF status ON prijave`,
		`BEFORE INSERT ON record_versions`,
		`BEFORE INSERT ON record_versions WHEN json_extract(NEW.payload, '$.naslov') = 'Promijenjeno'`, // zapis spajanja prođe, izmjena ne
	} {
		_, err := a.db.Exec(`CREATE TRIGGER kvar ` + okidac + ` BEGIN SELECT RAISE(ABORT, 'kvar'); END`)
		nuzno(t, err)
		p := prijavaNa(t, a)
		zateceno := p.UpdatedAt
		p.Naslov = "Promijenjeno"
		if err := repo.Rijesi(ctxRaz, p); err == nil || !p.UpdatedAt.Equal(zateceno) {
			t.Errorf("%s: rješenje %v, vrijeme %v", okidac, err, p.UpdatedAt)
		}
		if err := repo.Save(ctxRaz, p); err == nil {
			t.Errorf("%s: spremljeno", okidac)
		}
		if err := repo.Urudzbiraj(ctxRaz, p, nil, ""); err == nil {
			t.Errorf("%s: urudžba upisana", okidac)
		}
		_, err = a.db.Exec(`DROP TRIGGER kvar`)
		nuzno(t, err)
		if je := stanjePrijave(prijavaNa(t, a)); je != prije || svihVerzija(t, a) != verzija {
			t.Errorf("%s: %s, verzija %d; htio %s, %d", okidac, je, svihVerzija(t, a), prije, verzija)
		}
	}
	p := prijavaNa(t, a)
	_, err := a.db.Exec(`UPDATE record_versions SET payload = '{' WHERE version_id = (SELECT MAX(version_id) FROM record_versions)`)
	nuzno(t, err)
	if err := repo.Rijesi(ctxRaz, p); err == nil {
		t.Error("upisano preko verzije koja se ne da pročitati")
	}
	_, err = a.db.Exec(`UPDATE prijave SET podaci = '{'`)
	nuzno(t, err)
	if err := repo.Rijesi(ctxRaz, p); err == nil {
		t.Error("upisano preko prijave koja se ne da pročitati")
	}
	a.db.Close()
	if err := repo.Rijesi(ctxRaz, p); err == nil {
		t.Error("upisano u zatvorenu bazu")
	}
}
