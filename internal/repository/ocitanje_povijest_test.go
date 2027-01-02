package repository

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/ledger"
	"gocop/internal/models"
)

// Ciljani testovi izbora verzije očitanja iz povijesti. Letve i brojevi su
// izmišljeni.

// vratiNovuPrethodnuOcitanja vraća pravilo prethodne verzije očitanja kakvo
// postavlja init.
func vratiNovuPrethodnuOcitanja() {
	ledger.PostaviPrethodnu(EntityReadings, prethodnaVerzijaOcitanja)
}

type ciljOcitanja struct {
	*mrezaOcitanja
	p *zapisTesta
}

func noviCiljOcitanja(t *testing.T) ciljOcitanja {
	t.Helper()
	m := novaMrezaOcitanja(t, 1, 0)
	z := &zapisTesta{id: uuid.New(), kad: time.Date(2026, 3, 1, 8, 0, 0, 0, time.UTC), l: 300}
	m.z = append(m.z, z)
	m.uvezi(0, z)
	m.posalji(0, 1, 0)
	m.posalji(0, 2, 0)
	return ciljOcitanja{m, z}
}

func (c ciljOcitanja) sad(n int) *models.Reading { return ocitanjeProbe(c.t, c.repo[n], c.p.id) }

func (c ciljOcitanja) stanje(n int) string {
	rd := c.sad(n)
	if rd == nil {
		return "nema"
	}
	return formatBroja(rd.LevelCm) + "/" + formatBroja(rd.SirovoCm) + "/" + rd.Note
}

func (c ciljOcitanja) osoba(n int, cm *int, note string) {
	c.t.Helper()
	rd := c.sad(n)
	rd.LevelCm = cm
	if note != "" {
		rd.Note = note
	}
	if err := c.repo[n].Update(context.Background(), rd); err != nil {
		c.t.Fatal(err)
	}
	time.Sleep(2 * time.Millisecond)
}

func (c ciljOcitanja) brise(n int) {
	c.t.Helper()
	if err := c.repo[n].ObrisiKao(context.Background(), c.p.id, "osoba"); err != nil {
		c.t.Fatal(err)
	}
	time.Sleep(2 * time.Millisecond)
}

func (c ciljOcitanja) program(n, pomak int) bool {
	ok := c.auto(n, c.p, c.sad(n), pomak)
	time.Sleep(2 * time.Millisecond)
	return ok
}

func (c ciljOcitanja) pokreni(n int) {
	c.t.Helper()
	if _, err := ObnoviPovrsinu(context.Background(), c.cv[n].db, c.cv[n].rec); err != nil {
		c.t.Fatal(err)
	}
}

func (c ciljOcitanja) ispis(opis string) {
	c.t.Helper()
	vs, err := c.cv[1].rec.History(context.Background(), EntityReadings, c.p.id.String())
	if err != nil {
		c.t.Fatal(err)
	}
	c.t.Logf("%s: a=%s b=%s c=%s; zadnja verzija u knjizi: %s, verzija: %d", opis, c.stanje(0), c.stanje(1), c.stanje(2), sadrzajVerzijeOcitanja(vs[0]), len(vs))
}

// 1a: osoba upiše vrijednost uređaja, pa vrati prijašnji broj.
func TestOcitanjeCiljBrojOsobe(t *testing.T) {
	c := noviCiljOcitanja(t)
	c.program(1, -42) // 258/300
	c.posalji(1, 0, 0)
	c.brise(0)
	c.osoba(1, cmProbe(300), "")
	c.osoba(1, cmProbe(258), "") // zadnja riječ osobe: 258
	if c.stanje(1) != "258/300/" {
		t.Fatal(c.stanje(1))
	}
	c.doMira()
	c.ispis("osoba zadnje upisala 258")
	for n := 0; n < 3; n++ {
		if rd := c.sad(n); rd == nil || rd.LevelCm == nil || *rd.LevelCm != 258 {
			t.Errorf("računalo %d: broj 258 koji je osoba zadnji upisala ne stoji: %s", n, c.stanje(n))
		}
	}
}

// 1b: trag osobe ne da se pročitati.
func TestOcitanjeCiljTragNecitljiv(t *testing.T) {
	c := noviCiljOcitanja(t)
	c.program(1, -42)
	c.posalji(1, 0, 0)
	c.brise(0)
	c.osoba(1, cmProbe(300), "")
	c.posalji(1, 0, 0)
	c.ispis("trag čitljiv")
	if c.stanje(0) != "300/-/" {
		t.Errorf("i s čitljivim tragom: %s", c.stanje(0))
	}
	if _, err := c.cv[0].db.Exec(`UPDATE record_versions SET created_at = 123 WHERE entity = ?`, EntityOdbacena); err != nil {
		t.Fatal(err)
	}
	_, err := ObnoviPovrsinu(context.Background(), c.cv[0].db, c.cv[0].rec)
	c.ispis(fmt.Sprintf("trag nečitljiv na a, greška obnove: %v", err))
	if c.stanje(0) != "300/-/" {
		t.Errorf("broj osobe nestao bez ikakve poruke: %s", c.stanje(0))
	}
}

// 1c: trag stigne poslije očitanja, u zasebnoj primjeni.
func TestOcitanjeCiljTragKasni(t *testing.T) {
	ctx := context.Background()
	c := noviCiljOcitanja(t)
	c.program(1, -42)
	c.posalji(1, 0, 0)
	c.brise(0)
	c.osoba(1, cmProbe(300), "")
	g, err := c.cv[0].rec.Frontier(ctx)
	if err != nil {
		t.Fatal(err)
	}
	vs, err := c.cv[1].rec.Delta(ctx, g, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	var trag, ocit []ledger.Version
	for _, v := range vs {
		if v.Entity == EntityOdbacena {
			trag = append(trag, v)
		} else {
			ocit = append(ocit, v)
		}
	}
	t.Logf("trag ispred očitanja po oznaci: %v; isti kanal: %v", trag[0].VersionID < ocit[len(ocit)-1].VersionID, trag[0].Channel == ocit[len(ocit)-1].Channel)
	for i, p := range [][]ledger.Version{ocit, trag} {
		if _, err := c.cv[0].rec.Apply(ctx, p); err != nil {
			t.Fatal(err)
		}
		if err := ApplyVersions(ctx, c.cv[0].db, c.cv[0].rec, p); err != nil {
			t.Fatal(err)
		}
		t.Logf("poslije %d. primjene na a: %s", i+1, c.stanje(0))
	}
	if c.stanje(0) != "300/-/" {
		t.Errorf("i kad je trag stigao, broj osobe ne stoji: %s", c.stanje(0))
	}
	c.pokreni(0)
	t.Logf("poslije ponovnog pokretanja: %s", c.stanje(0))
}

// 2a: napomena osobe na grani koja ne zna za brisanje, pa novi ispravak.
func TestOcitanjeCiljPetljaIspravka(t *testing.T) {
	for _, dva := range []bool{false, true} {
		t.Run(fmt.Sprintf("ispravlja i drugo računalo %v", dva), func(t *testing.T) {
			c := noviCiljOcitanja(t)
			c.brise(0)
			c.osoba(1, cmProbe(300), "voda mutna")
			c.program(1, -42)
			c.doMira()
			c.ispis("poslije razmjene")
			if c.stanje(0) != c.stanje(1) {
				t.Errorf("računala se razlikuju: a=%s b=%s", c.stanje(0), c.stanje(1))
			}
			novih := 0
			for sat := 0; sat < 24; sat++ {
				if dva {
					if c.program(0, -42) {
						novih++
					}
				} else if sat%8 == 0 {
					c.pokreni(1)
				}
				if c.program(1, -42) {
					novih++
				}
				c.doMira()
			}
			c.ispis("poslije 24 kruga")
			if novih > 0 {
				t.Errorf("program je u 24 kruga isti sat ispravio %d puta", novih)
			}
		})
	}
}

// 2b: osoba vrati obrisano, knjiga se sažme, program se ponovno pokrene.
func TestOcitanjeCiljVracenoPaSazeto(t *testing.T) {
	ctx := context.Background()
	c := noviCiljOcitanja(t)
	c.program(1, -42)
	c.posalji(1, 0, 0)
	rd := c.sad(0)
	if err := c.repo[0].IspraviPreuzeta(ctx, IspravakOcitanja{Radnja: RadnjaUkloni, Uvjet: UvjetSve},
		[]StavkaIspravka{{ID: c.p.id.String(), Letva: c.letva.Code, Kad: c.p.kad, Stara: float64(*rd.LevelCm)}}, "p-1", time.Now()); err != nil {
		t.Fatal(err)
	}
	if rd := c.sad(0); rd != nil { // kiša drži redak, pa ga briše osoba
		c.brise(0)
	}
	c.doMira()
	st, _, err := c.repo[1].PlanVracanja(ctx, []LetvaIspravka{{ID: c.letva.ID.String(), Sifra: c.letva.Code}}, c.p.kad, c.p.kad, false, "")
	if err != nil || len(st) != 1 {
		t.Fatal(st, err)
	}
	if err := c.repo[1].Vrati(ctx, st, time.Now()); err != nil {
		t.Fatal(err)
	}
	time.Sleep(2 * time.Millisecond)
	c.ispis("osoba na b vratila")
	c.program(1, 15)
	c.doMira()
	c.ispis("poslije ispravka i razmjene")
	c.sazmi(1)
	c.ispis("b sažeo")
	for n := 0; n < 3; n++ {
		c.pokreni(n)
	}
	c.ispis("poslije ponovnog pokretanja")
	if c.stanje(1) == "nema" || c.stanje(0) != c.stanje(1) {
		t.Errorf("vraćeno očitanje poslije sažimanja: a=%s b=%s", c.stanje(0), c.stanje(1))
	}
}

// 2c: računalo sažme knjigu prije nego što brisanje stigne.
func TestOcitanjeCiljSazetoPrijeBrisanja(t *testing.T) {
	c := noviCiljOcitanja(t)
	c.brise(0)
	c.program(1, -42)
	c.posalji(1, 2, 0) // c dobije prvi ispravak prije sažimanja na b
	c.program(1, 0)
	c.sazmi(1)
	c.doMira()
	c.ispis("b sažeo prije brisanja")
	if c.stanje(0) != c.stanje(1) {
		t.Errorf("računala se trajno razlikuju: a=%s b=%s c=%s", c.stanje(0), c.stanje(1), c.stanje(2))
	}
}

// 2d: vraćanje stigne u kasnijem paketu od ispravka koji se na njega nastavlja.
func TestOcitanjeCiljVracanjeKasnijiPaket(t *testing.T) {
	ctx := context.Background()
	c := noviCiljOcitanja(t)
	c.brise(0)
	// osoba na a vrati obrisano (nova verzija iza brisanja)
	vs, err := c.cv[0].rec.History(ctx, EntityReadings, c.p.id.String())
	if err != nil {
		t.Fatal(err)
	}
	kisa := 1.0
	rd := models.Reading{ID: c.p.id, StationID: c.letva.ID.String(), MeasuredAt: c.p.kad, LevelCm: cmProbe(300), RainMm: &kisa, Source: models.ReadingSourceImport, Origin: "hdv.voda.hr"}
	tx, err := c.cv[0].db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.repo[0].umetni(ctx, tx, &rd); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	c.posalji(0, 1, 0)
	time.Sleep(2 * time.Millisecond)
	c.program(1, -42)
	// c od b dobije pakete s ogradom po ključu: od a stigne samo prva nova (brisanje), od b ispravak
	g, err := c.cv[2].rec.Frontier(ctx)
	if err != nil {
		t.Fatal(err)
	}
	sve, err := c.cv[1].rec.Delta(ctx, g, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	prvi := c.posalji(1, 2, 1)
	t.Logf("nedostajalo %d verzija, prvi paket %d: c=%s (verzija prije: %d)", len(sve), prvi, c.stanje(2), len(vs))
	c.posalji(1, 2, 0)
	c.ispis("stiglo sve")
	if c.stanje(2) != c.stanje(1) {
		t.Errorf("c ima sve verzije, a površina je drukčija: b=%s c=%s", c.stanje(1), c.stanje(2))
	}
	c.pokreni(2)
	c.ispis("c ponovno pokrenut")
}

// 2e: nitko ništa nije obrisao; dva računala preuzela su isti sat, jedno bez vodostaja.
func TestOcitanjeCiljPreuzetoBezVodostaja(t *testing.T) {
	ctx := context.Background()
	c := noviCiljOcitanja(t)
	id, kad := uuid.New(), c.p.kad.Add(time.Hour)
	kisa := 2.0
	bez := models.Reading{ID: id, StationID: c.letva.ID.String(), MeasuredAt: kad, RainMm: &kisa, Source: models.ReadingSourceImport, Origin: "hdv.voda.hr"}
	s := bez
	s.LevelCm = cmProbe(300)
	for n, rd := range []models.Reading{bez, s} {
		if _, err := c.repo[n].ImportBatch(ctx, []models.Reading{rd}); err != nil {
			t.Fatal(err)
		}
		time.Sleep(2 * time.Millisecond)
	}
	c.p = &zapisTesta{id: id, kad: kad, l: 300}
	c.program(1, -42)
	c.doMira()
	c.ispis("nitko nije brisao")
	if c.stanje(0) != "258/300/" {
		t.Errorf("ispravljen vodostaj ne stoji: a=%s b=%s", c.stanje(0), c.stanje(1))
	}
}

// 1d: izmjena osobe iz ranijeg izdanja: vrijednost uređaja ostala je uz broj, a traga nema.
func TestOcitanjeCiljStaraIzmjenaOsobe(t *testing.T) {
	c := noviCiljOcitanja(t)
	c.program(1, -42)
	c.posalji(1, 0, 0)
	c.brise(0)
	ctx := context.Background()
	rd := c.sad(1)
	rd.LevelCm = cmProbe(277) // osoba upisala 277; sirovo_cm = 300 ostaje kao u starijem izdanju
	tx, err := c.cv[1].db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.repo[1].prepisi(ctx, tx, rd); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	c.doMira()
	c.ispis("osoba u starom izdanju upisala 277")
	if rd := c.sad(0); rd == nil || rd.LevelCm == nil || *rd.LevelCm != 277 {
		t.Errorf("broj osobe 277 nestao: %s", c.stanje(0))
	}
}

// TestOcitanjePovijestRubniSlucajevi pokriva rubne slučajeve izbora verzije,
// zaštite pri sažimanju i brisanju pojedine verzije, uklanjanja kvarova,
// vraćanja upisanog s poljem program i upita obrisanih preuzetih očitanja.
func TestOcitanjePovijestRubniSlucajevi(t *testing.T) {
	ctx := context.Background()

	// Prazna povijest i nečitljiv JSON.
	if v := ocitanjeNaPovrsini(nil); v.VersionID != "" {
		t.Errorf("prazna povijest: %+v", v)
	}
	los := ledger.Version{VersionID: "v-1", Payload: []byte("{neispravno")}
	if got := odlukaOsobe(los); got != "v-1" {
		t.Errorf("odlukaOsobe za neispravan JSON: %q", got)
	}
	if jeBrziProgramBezOdluke([]byte(`{"program":{}}`)) || jeBrziProgramBezOdluke([]byte(`{"iza":""}`)) ||
		jeBrziProgramBezOdluke([]byte(`{"program":{"kad":"","iza":""}}`)) ||
		jeBrziProgramBezOdluke([]byte(`{"program":{"kad":"nije-datum","iza":""},"updated_at":"nije-datum"}`)) ||
		jeBrziProgramBezOdluke([]byte(`{"program":{"kad":"2026-01-01T00:00:00Z","iza":""},"updated_at":"2026-01-02T00:00:00Z"}`)) ||
		jeBrziProgramBezOdluke([]byte(`{"program":{"kad":"2026-01-01T00:00:00Z","iza":""},"extra":{},"updated_at":"2026-01-01T00:00:00Z"}`)) {
		t.Error("jeBrziProgramBezOdluke je lažno prihvatio neispravan ili različit zapis")
	}
	if jeBrzoPreuzeto([]byte(`{"source":"UVOZ","origin":"GOCOP"}`)) || jeBrzoPreuzeto([]byte(`{"source":"UVOZ"}`)) ||
		jeBrzoPreuzeto([]byte(`{"source":"UVOZ","origin":"hdv.voda.hr","x":{}}`)) {
		t.Error("jeBrzoPreuzeto je lažno prihvatio nepreuzeto ili ugniježđeno očitanje")
	}

	// Starije izdanje prenese polje program kroz spojiNepoznata, ali promijeni
	// updated_at, pa se ta izmjena osobe prepoznaje kao odluka osobe.
	t1 := time.Date(2026, 4, 1, 8, 0, 0, 0, time.UTC)
	t2 := t1.Add(time.Minute)
	prog := models.Reading{UpdatedAt: t1, Source: models.ReadingSourceImport, Program: &models.UpisPrograma{Kad: t1, Iza: ""}}
	preneseno := models.Reading{UpdatedAt: t2, Source: models.ReadingSourceImport, Program: &models.UpisPrograma{Kad: t1, Iza: ""}}
	if !jeUpisPrograma(prog) || jeUpisPrograma(preneseno) {
		t.Errorf("jeUpisPrograma: prog=%v preneseno=%v", jeUpisPrograma(prog), jeUpisPrograma(preneseno))
	}

	// VerzijaNaPovrsiniTx i DeleteVersionUz štite i važeću ne-zadnju verziju i
	// odluku osobe na koju se poziva važeći upis programa, a ne blokiraju kad
	// na površini stoji brisanje.
	c := noviCiljOcitanja(t)
	c.osoba(0, cmProbe(300), "potvrdila osoba")
	vOdluka := c.zadnja(0, c.p.id)
	c.program(0, -15) // upis programa s Iza = vOdluka
	tx, err := c.cv[0].db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	pov, err := povijestOcitanjaQ(ctx, tx, c.p.id.String())
	if err != nil || len(pov) < 3 {
		t.Fatalf("povijest: %d, %v", len(pov), err)
	}
	// Odluka osobe (vOdluka) na koju se program poziva mora biti zaštićena.
	var verOdluke, verUvoza ledger.Version
	for _, v := range pov {
		if v.VersionID == vOdluka {
			verOdluke = v
		}
		if v.Supersedes == "" {
			verUvoza = v
		}
	}
	prikazana, err := VerzijaNaPovrsiniTx(ctx, tx, verOdluke)
	if err != nil || !prikazana {
		t.Errorf("odluka osobe iza programa mora biti zaštićena: prikazana=%v err=%v", prikazana, err)
	}
	prikazanaUvoz, err := VerzijaNaPovrsiniTx(ctx, tx, verUvoza)
	if err != nil || prikazanaUvoz {
		t.Errorf("stari uvoz ne smije biti označen kao na površini: prikazana=%v err=%v", prikazanaUvoz, err)
	}
	// Nepostojeći zapis vraća false bez greške.
	nema, err := ocitanjeVerzijaNaPovrsini(ctx, tx, ledger.Version{Entity: EntityReadings, EntityID: uuid.NewString()})
	if err != nil || nema {
		t.Errorf("nepostojeće očitanje: %v, %v", nema, err)
	}
	_ = tx.Rollback()

	// Sažimanje čuva odluku osobe (Iza) i kad je upis programa zadnja verzija,
	// te radi i bez tablice readings.
	oznacena, err := zapisiSNeispravnima(ctx, c.cv[0].db)
	if err != nil || len(oznacena) != 1 || oznacena[0] != c.p.id.String() {
		t.Errorf("zapisiSNeispravnima s Iza: %v, %v", oznacena, err)
	}
	if _, err := c.cv[0].db.Exec(`ALTER TABLE readings RENAME TO readings_sakrivena`); err != nil {
		t.Fatal(err)
	}
	oznacenaBez, err := zapisiSNeispravnima(ctx, c.cv[0].db)
	if err != nil || len(oznacenaBez) != 1 {
		t.Errorf("zapisiSNeispravnima bez tablice readings: %v, %v", oznacenaBez, err)
	}
	if _, err := c.cv[0].db.Exec(`ALTER TABLE readings_sakrivena RENAME TO readings`); err != nil {
		t.Fatal(err)
	}

	// Kad je očitanje obrisano, a iza brisanja stoji automatski ispravak bez
	// znanja o brisanju: Postojeca ga i dalje vodi kao obrisano (spornoBrisanje),
	// zapisiSNeispravnima ga štiti, a ocitanjeVerzijaNaPovrsini štiti važeći
	// spomenik (dok za nadređeni ispravak programa vraća false).
	c2 := noviCiljOcitanja(t)
	c2.brise(0)
	c2.program(1, -20)
	c2.doMira()
	if cuvana, err := zapisiSNeispravnima(ctx, c2.cv[0].db); err != nil || len(cuvana) != 1 || cuvana[0] != c2.p.id.String() {
		t.Errorf("zapisiSNeispravnima za obrisano ispod programa: %v, %v", cuvana, err)
	}
	// VazeceVerzijeOcitanja vraća važeći spomenik, ne nadređeni ispravak programa.
	vazece, err := VazeceVerzijeOcitanja(ctx, c2.cv[0].rec, []string{c2.p.id.String(), uuid.NewString()})
	if err != nil || len(vazece) != 1 || !vazece[c2.p.id.String()].Archived {
		t.Errorf("VazeceVerzijeOcitanja: %+v, %v", vazece, err)
	}
	// Sažimanje na c2 čuva spomenik brisanja ispod novijeg automatskog ispravka.
	c2.sazmi(0)
	c2.pokreni(0)
	if rd := c2.sad(0); rd != nil {
		t.Errorf("sažimanje je obrisalo spomenik ispod programa: %+v", rd)
	}
	pVec := pracenjeOcitanja{zaProvjeru: map[string]bool{c2.p.id.String(): true}}
	if err := pVec.provjeriZaCuvanje(ctx, c2.cv[0].db, map[string]bool{c2.p.id.String(): true}); err != nil {
		t.Errorf("provjeriZaCuvanje već označenog: %v", err)
	}
	spremiste := NewJavniSpremiste(c2.cv[0].db, c2.repo[0])
	postojeca, err := spremiste.Postojeca(ctx, c2.letva.ID.String(), c2.p.kad.Add(-time.Hour), c2.p.kad.Add(time.Hour))
	if err != nil || !postojeca[c2.p.kad.UTC().Unix()] {
		t.Errorf("Postojeca mora zadržati obrisano očitanje sa spornom novijom verzijom: %v, %v", postojeca, err)
	}
	tx2, err := c2.cv[0].db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	pov2, err := povijestOcitanjaQ(ctx, tx2, c2.p.id.String())
	if err != nil || len(pov2) < 2 {
		t.Fatal(err)
	}
	if prikazana, err := ocitanjeVerzijaNaPovrsini(ctx, tx2, pov2[0]); err != nil || prikazana {
		t.Errorf("ispravak programa iznad brisanja ne smije biti na površini: %v, %v", prikazana, err)
	}
	var spomenik ledger.Version
	for _, v := range pov2 {
		if v.Archived {
			spomenik = v
		}
	}
	if prikazana, err := ocitanjeVerzijaNaPovrsini(ctx, tx2, spomenik); err != nil || !prikazana {
		t.Errorf("važeći spomenik ispod ispravka programa mora biti zaštićen: %v, %v", prikazana, err)
	}
	_ = tx2.Rollback()

	// VratiUpisano nosi polje program: pobjeđuje prepisivanje starijeg izdanja,
	// ali ne vraća očitanje koje je osoba u međuvremenu obrisala na drugom čvoru.
	c3 := noviCiljOcitanja(t)
	c3.osoba(0, cmProbe(277), "")
	time.Sleep(2 * time.Millisecond)
	// Računalo c (starije izdanje) ne zna za izmjenu osobe na a i pregazi broj
	// bez polja program.
	c3.stari = true
	c3.poStarom(2, func() {
		c3.ispraviStaro(2, models.IspravljenoOcitanje{ID: c3.p.id, LevelCm: 258, SirovoCm: cmProbe(300), PomakCm: -42})
	})
	c3.stari = false
	c3.doMira()
	// Na A osoba briše, dok B automatski pokrene VratiUpisano prije razmjene.
	c3.brise(0)
	time.Sleep(2 * time.Millisecond)
	nVr, err := c3.repo[1].VratiUpisano(ctx, c3.letva.ID.String())
	if err != nil || nVr != 1 {
		t.Fatalf("VratiUpisano na B: n=%d err=%v", nVr, err)
	}
	if rd := c3.sad(1); rd == nil || rd.LevelCm == nil || *rd.LevelCm != 277 {
		t.Fatalf("VratiUpisano na B nije vratio 277: %+v", rd)
	}
	c3.doMira()
	if rd := c3.sad(0); rd != nil {
		t.Errorf("VratiUpisano s poljem program vratio je očitanje koje je osoba obrisala: %+v", rd)
	}
	if rd := c3.sad(1); rd != nil {
		t.Errorf("na B brisanje osobe mora nadjačati VratiUpisano: %+v", rd)
	}
}

// TestOcitanjePovijestGreskeBaze pokriva grane grešaka baze u novim funkcijama
// očitanja (otkazan kontekst, kvar pri čitanju redaka i kvar pri upisu).
func TestOcitanjePovijestGreskeBaze(t *testing.T) {
	ctx := context.Background()
	c := noviCiljOcitanja(t)
	otkazan, odustani := context.WithCancel(ctx)
	odustani()

	if _, err := VazeceVerzijeOcitanja(otkazan, c.cv[0].rec, []string{c.p.id.String()}); err == nil {
		t.Error("VazeceVerzijeOcitanja s otkazanim kontekstom nije vratio grešku")
	}
	if _, err := cuvaSeOcitanje(otkazan, c.cv[0].db, c.p.id.String()); err == nil {
		t.Error("cuvaSeOcitanje s otkazanim kontekstom nije vratio grešku")
	}
	p := pracenjeOcitanja{bezOdluke: map[string]string{c.p.id.String(): "9"}, zaProvjeru: map[string]bool{c.p.id.String(): true}}
	if err := p.dodajZaCuvanje(otkazan, c.cv[0].db, map[string]bool{}); err == nil {
		t.Error("dodajZaCuvanje (bezOdluke) s otkazanim kontekstom nije vratio grešku")
	}
	p2 := pracenjeOcitanja{zaProvjeru: map[string]bool{c.p.id.String(): true}}
	if err := p2.dodajZaCuvanje(otkazan, c.cv[0].db, map[string]bool{}); err == nil {
		t.Error("dodajZaCuvanje (zaProvjeru) s otkazanim kontekstom nije vratio grešku")
	}
	spremiste := NewJavniSpremiste(c.cv[0].db, c.repo[0])
	if err := spremiste.dodajSpornaBrisanja(otkazan, []spornoBrisanje{{id: c.p.id.String(), kad: c.p.kad}}, map[int64]bool{}); err == nil {
		t.Error("dodajSpornaBrisanja s otkazanim kontekstom nije vratio grešku")
	}
	// Greška čitanja retka u prihvatiObrisanoPreuzeto.
	rows, err := c.cv[0].db.QueryContext(ctx, `SELECT 'id', '2026-03-01T08:00:00Z', 'nije-bool'`)
	if err != nil {
		t.Fatal(err)
	}
	if !rows.Next() {
		t.Fatal("očekivan redak")
	}
	if err := prihvatiObrisanoPreuzeto(rows, time.Time{}, time.Now(), map[int64]bool{}, nil); err == nil {
		t.Error("prihvatiObrisanoPreuzeto na krivoj vrsti stupca nije vratio grešku")
	}
	_ = rows.Close()

	// Greška Scan u oznaceneOdlukom kad stupac archived nije broj.
	txScan, err := c.cv[0].db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := txScan.ExecContext(ctx, `UPDATE record_versions SET archived = 'ne', supersedes = 'x' WHERE entity = ?`, EntityReadings); err != nil {
		t.Fatal(err)
	}
	if err := p.oznaceneOdlukom(ctx, txScan, map[string]bool{}); err == nil {
		t.Error("oznaceneOdlukom na oštećenom retku nije vratio grešku")
	}
	_ = txScan.Rollback()

	// Greške u zabiljeziProgram (otkazan kontekst, nestala knjiga, zabranjen upis kanala),
	// upisiBezKvaraUTx (greška naPovrsinu), isprazniProgramUTx i vratiUpisano.
	tx, err := c.cv[0].db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	rd := *c.sad(0)
	if err := c.repo[0].zabiljeziProgram(otkazan, tx, c.p.id.String()); err == nil {
		t.Error("zabiljeziProgram s otkazanim kontekstom nije vratio grešku")
	}
	if err := c.repo[0].isprazniProgramUTx(otkazan, tx, rd, time.Now()); err == nil {
		t.Error("isprazniProgramUTx s otkazanim kontekstom nije vratio grešku")
	}
	if err := c.repo[0].vratiUpisano(otkazan, tx, uzTragIzmjene{id: c.p.id.String(), upisano: &models.UpisaniVodostaj{Cm: cmProbe(290)}}); err == nil {
		t.Error("vratiUpisano s otkazanim kontekstom nije vratio grešku")
	}
	if _, err := tx.ExecContext(ctx, `DROP TABLE record_versions`); err != nil {
		t.Fatal(err)
	}
	if err := c.repo[0].zabiljeziProgram(ctx, tx, c.p.id.String()); err == nil {
		t.Error("zabiljeziProgram bez tablice record_versions nije vratio grešku")
	}
	_ = tx.Rollback()

	txKanal, err := c.cv[0].db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := txKanal.ExecContext(ctx, `CREATE TRIGGER odbij_kanal BEFORE UPDATE OF channel ON readings BEGIN SELECT RAISE(ABORT, 'ne'); END`); err != nil {
		t.Fatal(err)
	}
	if err := c.repo[0].zabiljeziProgram(ctx, txKanal, c.p.id.String()); err == nil {
		t.Error("zabiljeziProgram uz odbijen upis kanala nije vratio grešku")
	}
	_ = txKanal.Rollback()

	txKota, err := c.cv[0].db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := txKota.ExecContext(ctx, `DROP TABLE stations`); err != nil {
		t.Fatal(err)
	}
	rdKota := rd
	rdKota.KotaCm = cmProbe(8200)
	if err := upisiBezKvaraUTx(ctx, txKota, rdKota, time.Now()); err == nil {
		t.Error("upisiBezKvaraUTx bez tablice stations nije vratio grešku")
	}
	_ = txKota.Rollback()
}
