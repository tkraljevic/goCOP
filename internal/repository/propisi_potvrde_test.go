package repository

import (
	"errors"
	"testing"
	"time"

	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/propisi"
)

// Potvrde članaka (izvedba stanja, 30. 11. 2026.) na izmišljenom zakonu i
// izmjeni iz propisi_repo_test.go: upis, ponovna potvrda, razmjena,
// uklanjanje s izmjenom i propisom (brisanje ima prednost) i slaganje
// stanja iz onoga što je stiglo na drugo računalo.

// potvrdaClanka2 je potvrda prijedloga za članak 2. iz izmjene iz
func potvrdaClanka2(iz *models.IzmjenaPropisa) *models.PotvrdaClanka {
	return &models.PotvrdaClanka{IzmjenaID: iz.ID, Oznaka: "clanak-2", Potvrdio: "Pero Perić", PotvrdioID: "pperic",
		Dio: models.DioPropisa{Vrsta: models.DioClanak, Broj: "2.", Roditelj: "glava-i", Stavci: []models.StavakPropisa{
			{Tekst: "Pripremno stanje proglašava se kad voda poraste:", Tocke: []models.TockaPropisa{
				{Vrsta: models.TockaBroj, Oznaka: "1.", Tekst: "50 % iznad redovne razine na letvi r_1 uz obrambeni nasip"}}}}}}
}

// propisIzmjenaIPotvrda sprema izmišljeni zakon, izmjenu i potvrdu članka 2.
func propisIzmjenaIPotvrda(t *testing.T, c *cvor) (*models.Propis, *models.IzmjenaPropisa, *models.PotvrdaClanka) {
	t.Helper()
	p, iz := propisSIzmjenom(t, c)
	pt := potvrdaClanka2(iz)
	nuzno(t, NewPropisiRepository(c.db, c.rec).SpremiPotvrdu(ctxRaz, pt))
	return p, iz, pt
}

// Potvrda dobiva identitet iz izmjene i oznake dijela i propis iz izmjene,
// čita se po identitetu i na popisu propisa, a putuje u zajedničkom kanalu.
// Ponovna potvrda istog članka je nova verzija istog zapisa, s vremenom prve
// potvrde.
func TestPotvrdaClankaSeSpremaIPonavlja(t *testing.T) {
	c, repo := cvorPropisa(t, "ured")
	p, iz, pt := propisIzmjenaIPotvrda(t, c)
	if pt.ID != iz.ID+"-potvrda-clanak-2" || pt.PropisID != p.ID || pt.Dio.Oznaka != "clanak-2" || !pt.CreatedAt.Equal(pt.Potvrdjeno) {
		t.Fatalf("potvrda nakon spremanja: %+v", pt)
	}
	x, err := repo.Potvrda(ctxRaz, pt.ID)
	if err != nil || x == nil || x.Potvrdio != "Pero Perić" || x.Dio.Stavci[0].Tocke[0].Tekst != pt.Dio.Stavci[0].Tocke[0].Tekst {
		t.Fatalf("pročitana potvrda: %+v %v", x, err)
	}
	if v, err := c.rec.Latest(ctxRaz, EntityPropisiPotvrde, pt.ID); err != nil || v.Channel != "" {
		t.Errorf("potvrda nije u zajedničkom kanalu: %+v %v", v, err)
	}

	time.Sleep(2 * time.Millisecond)
	ponovna := potvrdaClanka2(iz)
	ponovna.Ispravljeno, ponovna.Potvrdio = true, "Ana Anić"
	ponovna.Dio.Stavci[0].Tocke[0].Tekst = "50 % iznad redovne razine na letvi r_1"
	nuzno(t, repo.SpremiPotvrdu(ctxRaz, ponovna))
	sve, err := repo.PotvrdeClanaka(ctxRaz, p.ID)
	if err != nil || len(sve) != 1 || sve[0].ID != pt.ID || !sve[0].Ispravljeno || sve[0].Potvrdio != "Ana Anić" {
		t.Fatalf("potvrde nakon ponovne potvrde: %+v %v", sve, err)
	}
	if !sve[0].CreatedAt.Equal(pt.CreatedAt) || !sve[0].Potvrdjeno.After(pt.Potvrdjeno) {
		t.Errorf("vremena ponovne potvrde: prva %v, nastala %v, potvrđena %v", pt.CreatedAt, sve[0].CreatedAt, sve[0].Potvrdjeno)
	}
	if n := brojRedaka(t, c.db, `SELECT count(*) FROM record_versions WHERE entity = ? AND entity_id = ?`, EntityPropisiPotvrde, pt.ID); n != 2 {
		t.Errorf("u knjizi je %d verzija potvrde, a trebaju 2", n)
	}
	if x, err := repo.Potvrda(ctxRaz, "nema"); err != nil || x != nil {
		t.Errorf("potvrda koje nema: %+v %v", x, err)
	}
}

// Potvrda dijela izmjene koje nema ne upisuje ništa.
func TestPotvrdaBezIzmjene(t *testing.T) {
	c, repo := cvorPropisa(t, "ured")
	err := repo.SpremiPotvrdu(ctxRaz, &models.PotvrdaClanka{IzmjenaID: "nema", Oznaka: "clanak-1"})
	if !errors.Is(err, ErrNemaIzmjenePropisa) {
		t.Errorf("potvrda bez izmjene: %v", err)
	}
	if ima(t, c, `SELECT count(*) FROM record_versions`) {
		t.Error("potvrda bez izmjene upisala je verziju")
	}
}

// Potvrda stiže na drugo računalo; ista verzija primljena dvaput daje isto,
// a stanje složeno iz onoga što je stiglo potvrđeno je i nosi potvrđen
// tekst.
func TestPotvrdaStizeNaDrugiCvor(t *testing.T) {
	sNedovrsenima(t)
	ured, server := noviCvor(t, "ured"), noviCvor(t, "server")
	p, iz, pt := propisIzmjenaIPotvrda(t, ured)
	posalji(t, ured, server)
	v, err := ured.rec.Latest(ctxRaz, EntityPropisiPotvrde, pt.ID)
	nuzno(t, err)
	nuzno(t, primiPaket(t, server, *v))
	nuzno(t, primiPaket(t, server, *v))
	repo := NewPropisiRepository(server.db, server.rec)
	x, err := repo.Potvrda(ctxRaz, pt.ID)
	if err != nil || x == nil || x.PotvrdioID != "pperic" || !x.Potvrdjeno.Equal(pt.Potvrdjeno) {
		t.Fatalf("potvrda na primatelju: %+v %v", x, err)
	}
	slozni(t, ured, server)

	propis, err := repo.Get(ctxRaz, p.ID)
	nuzno(t, err)
	izmjene, err := repo.Izmjene(ctxRaz, p.ID)
	nuzno(t, err)
	potvrde, err := repo.PotvrdeClanaka(ctxRaz, p.ID)
	nuzno(t, err)
	s := propisi.SloziStanje(*propis, izmjene, potvrde, 1)
	if !s.Potvrdeno || s.Izmjena.ID != iz.ID || s.VrijediOd != iz.StupaNaSnagu {
		t.Fatalf("stanje na primatelju: potvrđeno %v, čekaju %+v", s.Potvrdeno, s.Cekaju)
	}
	if d := s.Dijelovi[3]; d.Dio.Oznaka != "clanak-2" || d.IzmjenaID != iz.ID || d.Dio.Stavci[0].Tocke[0].Tekst != pt.Dio.Stavci[0].Tocke[0].Tekst {
		t.Errorf("članak 2. u stanju: %+v", d)
	}
}

// Potvrda koja stigne prije svoje izmjene čeka među nedovršenima i upiše se
// čim izmjena stigne.
func TestPotvrdaPrijeIzmjeneCeka(t *testing.T) {
	sNedovrsenima(t)
	ured, server := noviCvor(t, "ured"), noviCvor(t, "server")
	p, iz, pt := propisIzmjenaIPotvrda(t, ured)
	verzija := func(entitet, id string) ledger.Version {
		v, err := ured.rec.Latest(ctxRaz, entitet, id)
		nuzno(t, err)
		return *v
	}
	nuzno(t, primiPaket(t, server, verzija(EntityPropisi, p.ID)))
	if err := primiPaket(t, server, verzija(EntityPropisiPotvrde, pt.ID)); err == nil {
		t.Fatal("potvrda bez izmjene prošla je strani ključ")
	}
	if !nedovrsen(EntityPropisiPotvrde + "|" + pt.ID) {
		t.Fatal("potvrda ne čeka izmjenu")
	}
	nuzno(t, primiPaket(t, server, verzija(EntityPropisiIzmjene, iz.ID)))
	if x, err := NewPropisiRepository(server.db, server.rec).Potvrda(ctxRaz, pt.ID); err != nil || x == nil {
		t.Fatalf("potvrda nije upisana kad je stigla izmjena: %+v %v", x, err)
	}
	slozni(t, ured, server)
}

// Uklonjena izmjena odnosi potvrde: onu na površini i onu koja je samo u
// knjizi. Spomenici nose razlog, a površina je prazna i na računalu koje
// primi uklanjanje.
func TestUklanjanjeIzmjeneOdnosiPotvrde(t *testing.T) {
	sNedovrsenima(t)
	ured, server := noviCvor(t, "ured"), noviCvor(t, "server")
	repo := NewPropisiRepository(ured.db, ured.rec)
	_, iz, pt := propisIzmjenaIPotvrda(t, ured)
	samoUKnjizi := potvrdaClanka2(iz)
	samoUKnjizi.Oznaka = "clanak-1"
	nuzno(t, repo.SpremiPotvrdu(ctxRaz, samoUKnjizi))
	_, err := ured.db.Exec(`DELETE FROM propisi_potvrde WHERE id = ?`, samoUKnjizi.ID)
	nuzno(t, err)
	posalji(t, ured, server)
	if !ima(t, server, `SELECT count(*) FROM propisi_potvrde`) {
		t.Fatal("potvrda nije stigla na server")
	}

	u := models.Uklanjanje{Razlog: "izmjena je krivo učitana", Tko: "Pero Perić", Kad: time.Date(2026, 11, 30, 9, 0, 0, 0, time.UTC)}
	nuzno(t, repo.UkloniIzmjenu(ctxRaz, iz.ID, u))
	if r := razlogUklanjanja(t, ured, EntityPropisiPotvrde, pt.ID); r == nil || r.Razlog != u.Razlog {
		t.Errorf("spomenik potvrde: %+v", r)
	}
	if zivaUKnjizi(t, ured, EntityPropisiPotvrde, samoUKnjizi.ID) {
		t.Error("potvrda koja je bila samo u knjizi ostala je živa")
	}
	posalji(t, ured, server)
	for _, c := range []*cvor{ured, server} {
		if ima(t, c, `SELECT count(*) FROM propisi_potvrde`) || ima(t, c, `SELECT count(*) FROM propisi_izmjene`) {
			t.Errorf("%s: nakon uklanjanja izmjene ostala je potvrda ili izmjena", c.ime)
		}
	}
	novi := noviCvor(t, "novi")
	posalji(t, ured, novi)
	slozni(t, ured, server, novi)
}

// Uklonjen propis odnosi i potvrde, na izvoru i na primatelju.
func TestUklanjanjePropisaOdnosiPotvrde(t *testing.T) {
	sNedovrsenima(t)
	ured, server := noviCvor(t, "ured"), noviCvor(t, "server")
	p, _, pt := propisIzmjenaIPotvrda(t, ured)
	posalji(t, ured, server)
	u := models.Uklanjanje{Razlog: "učitan je krivi zakon", Tko: "Pero Perić"}
	nuzno(t, NewPropisiRepository(ured.db, ured.rec).Ukloni(ctxRaz, p.ID, u))
	if r := razlogUklanjanja(t, ured, EntityPropisiPotvrde, pt.ID); r == nil || r.Tko != u.Tko {
		t.Errorf("spomenik potvrde: %+v", r)
	}
	posalji(t, ured, server)
	for _, c := range []*cvor{ured, server} {
		if ima(t, c, `SELECT count(*) FROM propisi_potvrde`) {
			t.Errorf("%s: potvrda uklonjenog propisa ostala je na površini", c.ime)
		}
	}
	slozni(t, ured, server)
}

// ukloniDokTerenPotvrduje: ured učita propis i izmjenu, teren ih primi i
// potvrdi članak, a ured u isto vrijeme ukloni izmjenu; zatim razmjena u
// oba smjera
func ukloniDokTerenPotvrduje(t *testing.T) (ured, teren *cvor, iz *models.IzmjenaPropisa, pt *models.PotvrdaClanka) {
	t.Helper()
	ured, teren = noviCvor(t, "ured"), noviCvor(t, "teren")
	_, iz = propisSIzmjenom(t, ured)
	razmijeni(t, ured, teren)
	pt = potvrdaClanka2(iz)
	nuzno(t, NewPropisiRepository(teren.db, teren.rec).SpremiPotvrdu(ctxRaz, pt))
	nuzno(t, NewPropisiRepository(ured.db, ured.rec).UkloniIzmjenu(ctxRaz, iz.ID, models.Uklanjanje{Razlog: "zamijenjena"}))
	razmijeni(t, teren, ured)
	razmijeni(t, ured, teren)
	return ured, teren, iz, pt
}

// Brisanje ima prednost (Odluke (13. 10. 2026.)): potvrda koju je teren
// upisao izmjeni koju je ured upravo uklonio ne ostaje ni na jednom
// računalu, ništa ne čeka, a nova računala dobiju isto.
func TestBrisanjeIzmjeneImaPrednostPredPotvrdom(t *testing.T) {
	sNedovrsenima(t)
	ured, teren, _, pt := ukloniDokTerenPotvrduje(t)
	for _, c := range []*cvor{ured, teren} {
		if ima(t, c, `SELECT count(*) FROM propisi_potvrde`) {
			t.Errorf("%s: potvrda uklonjene izmjene ostala je na površini", c.ime)
		}
		if !zivaUKnjizi(t, c, EntityPropisiPotvrde, pt.ID) {
			t.Errorf("%s: potvrda terena mora ostati živa u knjizi", c.ime)
		}
	}
	noviOdUreda, noviOdTerena := noviCvor(t, "novi od ureda"), noviCvor(t, "novi od terena")
	posalji(t, ured, noviOdUreda)
	posalji(t, teren, noviOdTerena)
	slozni(t, ured, teren, noviOdUreda, noviOdTerena)
}

// Kad ured istu izmjenu učita ponovno, vraća se i potvrda koja je u knjizi
// živa, na uredu odmah i na terenu razmjenom (zabiljeziSDjecom, vratiDjecu).
func TestPonovnoUcitanaIzmjenaVracaPotvrdu(t *testing.T) {
	sNedovrsenima(t)
	ured, teren, iz, pt := ukloniDokTerenPotvrduje(t)
	ponovo := *iz
	ponovo.CreatedAt = time.Time{}
	nuzno(t, NewPropisiRepository(ured.db, ured.rec).SpremiIzmjenu(ctxRaz, &ponovo))
	razmijeni(t, ured, teren)
	for _, c := range []*cvor{ured, teren} {
		if x, err := NewPropisiRepository(c.db, c.rec).Potvrda(ctxRaz, pt.ID); err != nil || x == nil {
			t.Errorf("%s: potvrda se nije vratila s izmjenom: %+v %v", c.ime, x, err)
		}
	}
	novi := noviCvor(t, "novi nakon povratka")
	posalji(t, ured, novi)
	slozni(t, ured, teren, novi)
}

// „Vrati na prijedlog”: uklonjena potvrda ima spomenik s razlogom i odlazi
// i s drugog računala, pa dio opet čeka potvrdu. Potvrda koje nema ne
// upisuje ništa.
func TestUklanjanjePotvrde(t *testing.T) {
	sNedovrsenima(t)
	ured, server := noviCvor(t, "ured"), noviCvor(t, "server")
	repo := NewPropisiRepository(ured.db, ured.rec)
	p, _, pt := propisIzmjenaIPotvrda(t, ured)
	posalji(t, ured, server)
	nuzno(t, repo.UkloniPotvrdu(ctxRaz, pt.ID, models.Uklanjanje{Razlog: "vraćeno na prijedlog", Tko: "Ana Anić"}))
	if r := razlogUklanjanja(t, ured, EntityPropisiPotvrde, pt.ID); r == nil || r.Razlog != "vraćeno na prijedlog" {
		t.Errorf("spomenik potvrde: %+v", r)
	}
	posalji(t, ured, server)
	potvrde, err := NewPropisiRepository(server.db, server.rec).PotvrdeClanaka(ctxRaz, p.ID)
	if err != nil || len(potvrde) != 0 {
		t.Errorf("potvrde na serveru nakon uklanjanja: %+v %v", potvrde, err)
	}
	prije := brojRedaka(t, ured.db, `SELECT count(*) FROM record_versions`)
	nuzno(t, repo.UkloniPotvrdu(ctxRaz, pt.ID, models.Uklanjanje{Razlog: "opet"}))
	if poslije := brojRedaka(t, ured.db, `SELECT count(*) FROM record_versions`); poslije != prije {
		t.Errorf("uklanjanje onoga čega nema upisalo je %d verzija", poslije-prije)
	}
	slozni(t, ured, server)
}

// Svaka metoda potvrda javlja grešku baze, a neuspjela radnja ne upisuje
// verziju i ne odnosi potvrdu.
func TestPotvrdeKvarBaze(t *testing.T) {
	t.Run("zatvorena baza", func(t *testing.T) {
		c, repo := cvorPropisa(t, "ured")
		nuzno(t, c.db.Close())
		for ime, err := range map[string]error{
			"SpremiPotvrdu":  repo.SpremiPotvrdu(ctxRaz, &models.PotvrdaClanka{IzmjenaID: "x", Oznaka: "clanak-1"}),
			"UkloniPotvrdu":  repo.UkloniPotvrdu(ctxRaz, "x", models.Uklanjanje{}),
			"Potvrda":        drugo(repo.Potvrda(ctxRaz, "x")),
			"PotvrdeClanaka": drugo(repo.PotvrdeClanaka(ctxRaz, "x")),
		} {
			if err == nil {
				t.Errorf("%s na zatvorenoj bazi nije javio grešku", ime)
			}
		}
	})

	t.Run("pokvaren sadržaj", func(t *testing.T) {
		c, repo := cvorPropisa(t, "ured")
		p, iz, pt := propisIzmjenaIPotvrda(t, c)
		_, err := c.db.Exec(`UPDATE propisi_potvrde SET sadrzaj = 'nije json'`)
		nuzno(t, err)
		u := models.Uklanjanje{Razlog: "kvar"}
		for ime, err := range map[string]error{
			"SpremiPotvrdu":  repo.SpremiPotvrdu(ctxRaz, potvrdaClanka2(iz)),
			"UkloniPotvrdu":  repo.UkloniPotvrdu(ctxRaz, pt.ID, u),
			"UkloniIzmjenu":  repo.UkloniIzmjenu(ctxRaz, iz.ID, u),
			"Ukloni":         repo.Ukloni(ctxRaz, p.ID, u),
			"PotvrdeClanaka": drugo(repo.PotvrdeClanaka(ctxRaz, p.ID)),
		} {
			if err == nil {
				t.Errorf("%s s pokvarenom potvrdom nije javio grešku", ime)
			}
		}
		_, err = c.db.Exec(`UPDATE propisi_izmjene SET sadrzaj = 'nije json'`)
		nuzno(t, err)
		if err := repo.SpremiPotvrdu(ctxRaz, potvrdaClanka2(iz)); err == nil {
			t.Error("potvrda pokvarene izmjene nije javila grešku")
		}
	})

	t.Run("prevelika potvrda", func(t *testing.T) {
		c, repo := cvorPropisa(t, "ured")
		_, iz := propisSIzmjenom(t, c)
		pt := potvrdaClanka2(iz)
		pt.Dio.Stavci[0].Tekst = string(make([]byte, NajveciPropis))
		if err := repo.SpremiPotvrdu(ctxRaz, pt); !errors.Is(err, ErrPrevelikPropis) {
			t.Errorf("prevelika potvrda: %v", err)
		}
	})

	for _, s := range []struct {
		ime, okidac string
		radnja      func(repo *PropisiRepository, iz *models.IzmjenaPropisa, pt *models.PotvrdaClanka) error
	}{
		{"upis potvrde", `BEFORE UPDATE ON propisi_potvrde`, func(repo *PropisiRepository, iz *models.IzmjenaPropisa, _ *models.PotvrdaClanka) error {
			return repo.SpremiPotvrdu(ctxRaz, potvrdaClanka2(iz))
		}},
		{"verzija potvrde", `BEFORE INSERT ON record_versions WHEN NEW.entity = 'propisi_potvrde'`,
			func(repo *PropisiRepository, iz *models.IzmjenaPropisa, _ *models.PotvrdaClanka) error {
				return repo.SpremiPotvrdu(ctxRaz, potvrdaClanka2(iz))
			}},
		{"brisanje potvrde", `BEFORE DELETE ON propisi_potvrde`, func(repo *PropisiRepository, _ *models.IzmjenaPropisa, pt *models.PotvrdaClanka) error {
			return repo.UkloniPotvrdu(ctxRaz, pt.ID, models.Uklanjanje{Razlog: "kvar"})
		}},
		{"spomenik potvrde uz izmjenu", `BEFORE INSERT ON record_versions WHEN NEW.entity = 'propisi_potvrde' AND NEW.archived = 1`,
			func(repo *PropisiRepository, iz *models.IzmjenaPropisa, _ *models.PotvrdaClanka) error {
				return repo.UkloniIzmjenu(ctxRaz, iz.ID, models.Uklanjanje{Razlog: "kvar"})
			}},
		{"spomenik potvrde uz propis", `BEFORE INSERT ON record_versions WHEN NEW.entity = 'propisi_potvrde' AND NEW.archived = 1`,
			func(repo *PropisiRepository, iz *models.IzmjenaPropisa, _ *models.PotvrdaClanka) error {
				return repo.Ukloni(ctxRaz, iz.PropisID, models.Uklanjanje{Razlog: "kvar"})
			}},
	} {
		t.Run(s.ime, func(t *testing.T) {
			c, repo := cvorPropisa(t, "ured")
			_, iz, pt := propisIzmjenaIPotvrda(t, c)
			prije := brojRedaka(t, c.db, `SELECT count(*) FROM record_versions`)
			kvarOkidacem(t, c, "kvar", s.okidac)
			if err := s.radnja(repo, iz, pt); err == nil {
				t.Fatal("kvar nije javljen")
			}
			if poslije := brojRedaka(t, c.db, `SELECT count(*) FROM record_versions`); poslije != prije {
				t.Errorf("neuspjela radnja upisala je %d verzija", poslije-prije)
			}
			if !ima(t, c, `SELECT count(*) FROM propisi_potvrde WHERE id = ?`, pt.ID) {
				t.Error("neuspjela radnja odnijela je potvrdu")
			}
		})
	}
}

// Odluke (30. 11. 2026.) uz potvrde: potvrda bez otisaka dobiva otiske iz
// onoga što je na površini, a otisci koje preda pozivatelj (uz prijedlog
// koji je administrator gledao) ostaju. Kad se izmjena poslije učita s
// drugim uputama, potvrde zastare i članci opet čekaju, i na drugom
// računalu.
func TestOtisciIZastarjelaPotvrda(t *testing.T) {
	sNedovrsenima(t)
	ured, server := noviCvor(t, "ured"), noviCvor(t, "server")
	repo := NewPropisiRepository(ured.db, ured.rec)
	p, iz, pt := propisIzmjenaIPotvrda(t, ured)
	oi, op, _ := propisi.OtisciPotvrde(*p, []models.IzmjenaPropisa{*iz}, nil, iz.ID, "clanak-2")
	if pt.OtisakIzmjene != oi || pt.OtisakPrije != op || oi == "" {
		t.Errorf("izračunati otisci %q %q, a trebaju %q %q", pt.OtisakIzmjene, pt.OtisakPrije, oi, op)
	}
	predani := potvrdaClanka2(iz)
	predani.Oznaka, predani.OtisakIzmjene, predani.OtisakPrije = "clanak-1", "otisak-uputa", "otisak-teksta"
	nuzno(t, repo.SpremiPotvrdu(ctxRaz, predani))
	if x, err := repo.Potvrda(ctxRaz, predani.ID); err != nil || x.OtisakIzmjene != "otisak-uputa" || x.OtisakPrije != "otisak-teksta" {
		t.Errorf("predani otisci: %+v %v", x, err)
	}

	promijenjena := *iz
	promijenjena.Upute = append([]models.UputaIzmjene(nil), iz.Upute...)
	promijenjena.Upute[0].Novi = "nasip prvog reda"
	nuzno(t, repo.SpremiIzmjenu(ctxRaz, &promijenjena))
	posalji(t, ured, server)
	srepo := NewPropisiRepository(server.db, server.rec)
	propis, err := srepo.Get(ctxRaz, p.ID)
	nuzno(t, err)
	izmjene, err := srepo.Izmjene(ctxRaz, p.ID)
	nuzno(t, err)
	potvrde, err := srepo.PotvrdeClanaka(ctxRaz, p.ID)
	nuzno(t, err)
	s := propisi.SloziStanje(*propis, izmjene, potvrde, 1)
	var zastarjele []string
	for _, c := range s.Cekaju {
		if c.Zastarjela {
			zastarjele = append(zastarjele, c.Oznaka)
		}
	}
	// članci čekaju redom kojim stoje u tekstu propisa
	if s.Potvrdeno || len(zastarjele) != 2 || zastarjele[0] != "clanak-1" || zastarjele[1] != "clanak-2" {
		t.Errorf("na serveru nakon promjene izmjene: potvrđeno %v, zastarjele %v", s.Potvrdeno, zastarjele)
	}
	slozni(t, ured, server)
}

// Izmjene su na popisu istim redom kojim se slaže stanje: po stupanju na
// snagu, bez dana stupanja po danu objave, a ne po broju Narodnih novina.
func TestIzmjeneRedomStupanja(t *testing.T) {
	_, repo := cvorPropisa(t, "ured")
	p := zakonNasipa(nnZakona)
	nuzno(t, repo.Spremi(ctxRaz, p))
	kasnija := izmjenaNasipa(p, models.IzdanjeNN{Godina: 2026, Broj: 10, Akt: 1})
	kasnija.StupaNaSnagu = "2026-12-01"
	ranija := izmjenaNasipa(p, models.IzdanjeNN{Godina: 2026, Broj: 90, Akt: 1})
	ranija.StupaNaSnagu, ranija.DatumObjave = "", "2026-07-01"
	nuzno(t, repo.SpremiIzmjenu(ctxRaz, kasnija))
	nuzno(t, repo.SpremiIzmjenu(ctxRaz, ranija))
	izmjene, err := repo.Izmjene(ctxRaz, p.ID)
	nuzno(t, err)
	if len(izmjene) != 2 || izmjene[0].ID != ranija.ID {
		t.Fatalf("red izmjena: %+v", izmjene)
	}
	if red := propisi.RedIzmjena(izmjene); red[0].ID != izmjene[0].ID || red[1].ID != izmjene[1].ID {
		t.Errorf("red stanja %s, %s nije red popisa", red[0].ID, red[1].ID)
	}
}

// Izračun otisaka javlja grešku kad se propis, druga izmjena ili druga
// potvrda istog propisa ne da pročitati, i ne upisuje ništa.
func TestOtisciPotvrdeKvarBaze(t *testing.T) {
	for _, s := range []struct{ ime, kvar string }{
		{"propis", `UPDATE propisi SET sadrzaj = 'nije json'`},
		{"druga izmjena", `UPDATE propisi_izmjene SET sadrzaj = 'nije json' WHERE id <> (SELECT izmjena_id FROM propisi_potvrde)`},
		{"potvrda drugog članka", `UPDATE propisi_potvrde SET sadrzaj = 'nije json'`},
	} {
		t.Run(s.ime, func(t *testing.T) {
			c, repo := cvorPropisa(t, "ured")
			p, iz, _ := propisIzmjenaIPotvrda(t, c)
			nuzno(t, repo.SpremiIzmjenu(ctxRaz, izmjenaNasipa(p, models.IzdanjeNN{Godina: 2026, Broj: 60, Akt: 900})))
			_, err := c.db.Exec(s.kvar)
			nuzno(t, err)
			prije := brojRedaka(t, c.db, `SELECT count(*) FROM record_versions`)
			nova := potvrdaClanka2(iz)
			nova.Oznaka = "clanak-1"
			if err := repo.SpremiPotvrdu(ctxRaz, nova); err == nil {
				t.Error("kvar nije javljen")
			}
			if poslije := brojRedaka(t, c.db, `SELECT count(*) FROM record_versions`); poslije != prije {
				t.Errorf("neuspjela potvrda upisala je %d verzija", poslije-prije)
			}
		})
	}
}
