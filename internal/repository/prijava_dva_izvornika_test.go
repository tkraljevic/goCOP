package repository

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/ledger"
	"gocop/internal/models"
)

const probniNacrtPrijave = "prijava-dvije-objave"

// racunalaSNacrtomPrijave stvara računala s istim nacrtom prijave s terena.
func racunalaSNacrtomPrijave(t *testing.T, imena ...string) []*cvor {
	t.Helper()
	predlozak := noviCvor(t, "predlozak")
	var out []*cvor
	for _, ime := range imena {
		out = append(out, kopijaCvora(t, predlozak, ime))
	}
	dan := time.Date(2026, 4, 10, 8, 0, 0, 0, models.Zagreb)
	nacrt := &models.PrijavaSTerena{
		ID: probniNacrtPrijave, UserID: "v-1", Ime: "Petra Perić", Sektor: "B", AreaID: 16,
		Godina: 2026, Vrsta: models.PrijavaPrijava, Naslov: "Procurivanje kod ustave",
		Opis: "primijećena voda uz nožicu nasipa", Datum: dan, Status: models.PrijavaNacrt, CreatedAt: dan,
	}
	nuzno(t, NewPrijavaRepository(out[0].db, out[0].rec).Save(ctxRaz, nacrt))
	for _, c := range out[1:] {
		posalji(t, out[0], c)
	}
	return out
}

func objaviNacrtNa(t *testing.T, c *cvor, broj int, pdfTekst, sazetak string) {
	t.Helper()
	repo := NewPrijavaRepository(c.db, c.rec)
	p, err := repo.Get(ctxRaz, probniNacrtPrijave)
	nuzno(t, err)
	kad := time.Now().UTC()
	p.Broj, p.Godina, p.Status, p.ObjavljenoAt = broj, 2026, models.PrijavaObjavljena, &kad
	nuzno(t, repo.Objavi(ctxRaz, p, []byte(pdfTekst), sazetak))
}

func urudzbirajSPDF(t *testing.T, c *cvor, klasa, urbroj, pdfTekst, sazetak string) {
	t.Helper()
	repo := NewPrijavaRepository(c.db, c.rec)
	p, err := repo.Get(ctxRaz, probniNacrtPrijave)
	nuzno(t, err)
	kad := time.Now().UTC()
	p.Klasa, p.Urbroj, p.PrimljenoAt = klasa, urbroj, &kad
	nuzno(t, repo.Urudzbiraj(ctxRaz, p, []byte(pdfTekst), sazetak))
}

func ocekujPrijavuIIzvornik(t *testing.T, c *cvor, klasa, urbroj, status, sazetak, pdfTekst string) {
	t.Helper()
	provjeri := func(faza string) {
		repo := NewPrijavaRepository(c.db, c.rec)
		p, err := repo.Get(ctxRaz, probniNacrtPrijave)
		nuzno(t, err)
		if p == nil || p.Klasa != klasa || p.Urbroj != urbroj || p.Status != status {
			t.Errorf("računalo %s (%s): prijava %+v, htio klasu %q urbroj %q status %q", c.ime, faza, p, klasa, urbroj, status)
		}
		iz, err := repo.Izvornik(ctxRaz, probniNacrtPrijave)
		nuzno(t, err)
		if iz == nil || iz.Sazetak != sazetak || string(iz.PDF) != pdfTekst {
			var dobivenPDF string
			if iz != nil {
				dobivenPDF = string(iz.PDF)
			}
			t.Errorf("računalo %s (%s): izvornik %+v (%q), htio sažetak %q (%q)", c.ime, faza, iz, dobivenPDF, sazetak, pdfTekst)
		}
	}
	provjeri("odmah")
	_, err := ponovnoPokretanje(t, c)
	nuzno(t, err)
	provjeri("poslije pokretanja")
}

// Kad je isti nacrt prijave objavljen na dva računala prije razmjene, a na
// prvome je uz objavu upisana klasa, nakon razmjene u bilo kojem redoslijedu
// (i kad verzije prijave stignu poslije izvornika) vrijede i klasa i PDF s
// bilješkom te klase.
func TestPDFPrijavePratiUrudzbuKodDvijeObjave(t *testing.T) {
	bazaPrenesenih(t)
	r := racunalaSNacrtomPrijave(t, "a", "b", "redom", "obrnuto", "kasna-prijava")
	a, b, redom, obrnuto, kasnaPrijava := r[0], r[1], r[2], r[3], r[4]

	objaviNacrtNa(t, a, 1, "%PDF-1.4 objava-a", "PDF objave a")
	urudzbirajSPDF(t, a, "325-01/26-01/11", "374-26-11", "%PDF-1.4 klasa-11", "PDF s klasom 11")
	objaviNacrtNa(t, b, 2, "%PDF-1.4 objava-b", "PDF objave b bez klase")

	posalji(t, a, b)
	posalji(t, b, a)

	sve, err := a.rec.Since(ctxRaz, "", 0)
	nuzno(t, err)
	for _, v := range sve {
		primi(t, redom, []ledger.Version{v})
	}
	obrnute := slices.Clone(sve)
	slices.Reverse(obrnute)
	for _, v := range obrnute {
		primi(t, obrnuto, []ledger.Version{v})
	}
	// Prvo svi izvornici i kasnija objava bez klase, a tek na kraju verzije s
	// prvog računala koje nose klasu.
	var izvornici, prijaveA, prijaveB []ledger.Version
	for _, v := range sve {
		switch {
		case v.Entity == EntityPrijaveIzvornici:
			izvornici = append(izvornici, v)
		case v.Entity == EntityPrijave && v.NodeID == b.rec.Cvor():
			prijaveB = append(prijaveB, v)
		case v.Entity == EntityPrijave:
			prijaveA = append(prijaveA, v)
		}
	}
	primi(t, kasnaPrijava, izvornici)
	primi(t, kasnaPrijava, prijaveB)
	primi(t, kasnaPrijava, prijaveA)

	for _, c := range r {
		ocekujPrijavuIIzvornik(t, c, "325-01/26-01/11", "374-26-11", models.PrijavaObjavljena, "PDF s klasom 11", "%PDF-1.4 klasa-11")
	}

	// Sažimanje knjige ne briše verziju PDF-a s važećom klasom.
	_, err = SazmiKnjigu(ctxRaz, a.db, a.rec, time.Now().Add(time.Hour))
	nuzno(t, err)
	ocekujPrijavuIIzvornik(t, a, "325-01/26-01/11", "374-26-11", models.PrijavaObjavljena, "PDF s klasom 11", "%PDF-1.4 klasa-11")

	// Naknadno rješavanje na drugom računalu upisuje zapis spajanja s istim
	// vremenom izmjene kao druga objava; PDF s klasom i dalje ostaje.
	pB, err := NewPrijavaRepository(b.db, b.rec).Get(ctxRaz, probniNacrtPrijave)
	nuzno(t, err)
	sad := time.Now().UTC()
	pB.Status, pB.RijesioID, pB.Rijesio, pB.RijesenoAt = models.PrijavaRijesena, "r-1", "Ivana Ivić", &sad
	nuzno(t, NewPrijavaRepository(b.db, b.rec).Rijesi(ctxRaz, pB))
	posalji(t, b, a)
	for _, c := range []*cvor{a, b} {
		ocekujPrijavuIIzvornik(t, c, "325-01/26-01/11", "374-26-11", models.PrijavaRijesena, "PDF s klasom 11", "%PDF-1.4 klasa-11")
	}

	// Nova urudžba s novim PDF-om zamjenjuje i klasu i PDF na oba računala.
	urudzbirajSPDF(t, b, "325-01/26-01/22", "374-26-22", "%PDF-1.4 klasa-22", "PDF s klasom 22")
	posalji(t, b, a)
	for _, c := range []*cvor{a, b} {
		ocekujPrijavuIIzvornik(t, c, "325-01/26-01/22", "374-26-22", models.PrijavaRijesena, "PDF s klasom 22", "%PDF-1.4 klasa-22")
	}

	// Zasebno spremljen sken (bez nove verzije prijave) ostaje važeći PDF.
	nuzno(t, NewPrijavaRepository(a.db, a.rec).SpremiIzvornik(ctxRaz, probniNacrtPrijave, []byte("%PDF-1.4 sken"), "Sken potpisanog"))
	posalji(t, a, b)
	for _, c := range []*cvor{a, b} {
		ocekujPrijavuIIzvornik(t, c, "325-01/26-01/22", "374-26-22", models.PrijavaRijesena, "Sken potpisanog", "%PDF-1.4 sken")
	}
}

// Rubni slučajevi izbora izvornika prijave iz povijesti verzija.
func TestIzvornikPrijaveNaPovrsiniRubovi(t *testing.T) {
	dan := time.Date(2026, 4, 10, 9, 0, 0, 0, models.Zagreb)
	t1, t2, t3, t4 := dan.Add(time.Minute), dan.Add(2*time.Minute), dan.Add(3*time.Minute), dan.Add(4*time.Minute)

	vP := func(id, sup, cvor string, kad time.Time, klasa string) ledger.Version {
		p := objavljenaPrijava(probniNacrtPrijave, 1, dan)
		p.Klasa, p.UpdatedAt = klasa, kad
		v := verzijaZaProbu(t, id, sup, p)
		v.NodeID = cvor
		return v
	}
	vI := func(id, cvor string, kad time.Time, sazetak string) ledger.Version {
		sadrzaj, err := json.Marshal(models.IzvornikLista{ListID: probniNacrtPrijave, Otisak: "o-" + id, Sazetak: sazetak, UpdatedAt: kad})
		nuzno(t, err)
		return ledger.Version{VersionID: id, Entity: EntityPrijaveIzvornici, EntityID: probniNacrtPrijave, NodeID: cvor, Payload: sadrzaj}
	}

	pObjavaA := vP("p1", "", "a", t1, "")
	pUrudzbaA := vP("p2", "p1", "a", t2, "k-1")
	pObjavaB := vP("p3", "", "b", t3, "")
	pObrisan := pObjavaB
	pObrisan.Archived = true

	iObjavaA := vI("i1", "a", t1, "objava-a")
	iUrudzbaA := vI("i2", "a", t2, "klasa-1")
	iObjavaB := vI("i3", "b", t3, "objava-b")
	iSken := vI("i4", "b", t4, "sken")
	iObrisan := iObjavaB
	iObrisan.Archived = true
	iArhiviranaUrudzba := iUrudzbaA
	iArhiviranaUrudzba.Archived = true
	iBezVremena := vI("i5", "b", time.Time{}, "bez-vremena")
	iNecitljiv := ledger.Version{VersionID: "i6", Entity: EntityPrijaveIzvornici, EntityID: probniNacrtPrijave, NodeID: "b", Payload: []byte("{")}

	for ime, s := range map[string]struct {
		izvornici, prijave []ledger.Version
		htio               string
	}{
		"obrisan zadnji izvornik":               {[]ledger.Version{iObrisan, iUrudzbaA}, []ledger.Version{pObjavaB, pUrudzbaA, pObjavaA}, "i3"},
		"bez verzija prijave":                   {[]ledger.Version{iObjavaB, iUrudzbaA}, nil, "i3"},
		"obrisana prijava":                      {[]ledger.Version{iObjavaB, iUrudzbaA}, []ledger.Version{pObrisan, pUrudzbaA}, "i3"},
		"nema urudžbe":                          {[]ledger.Version{iObjavaB, iObjavaA}, []ledger.Version{pObjavaB, pObjavaA}, "i3"},
		"zaseban sken bez verzije prijave":      {[]ledger.Version{iSken, iUrudzbaA}, []ledger.Version{pObjavaB, pUrudzbaA, pObjavaA}, "i4"},
		"nečitljiv zadnji izvornik":             {[]ledger.Version{iNecitljiv, iUrudzbaA}, []ledger.Version{pObjavaB, pUrudzbaA, pObjavaA}, "i6"},
		"zadnji izvornik bez vremena":           {[]ledger.Version{iBezVremena, iUrudzbaA}, []ledger.Version{pObjavaB, pUrudzbaA, pObjavaA}, "i5"},
		"zadnji već nosi važeću urudžbu":        {[]ledger.Version{iUrudzbaA, iObjavaA}, []ledger.Version{pUrudzbaA, pObjavaA}, "i2"},
		"urudžba bez živog PDF-a ostavlja novi": {[]ledger.Version{iObjavaB, iArhiviranaUrudzba, iObjavaA}, []ledger.Version{pObjavaB, pUrudzbaA, pObjavaA}, "i3"},
		"bira PDF važeće urudžbe":               {[]ledger.Version{iObjavaB, iUrudzbaA, iObjavaA}, []ledger.Version{pObjavaB, pUrudzbaA, pObjavaA}, "i2"},
	} {
		if je := izvornikPrijaveNaPovrsini(s.izvornici, s.prijave); je.VersionID != s.htio {
			t.Errorf("%s: dobiveno %s, htio %s", ime, je.VersionID, s.htio)
		}
	}

	if !istiIzvornikNaPovrsini(iObrisan, "o-i3", "objava-b", t3) {
		t.Error("obrisan izvornik mora se preskočiti pri usklađivanju")
	}
	if !istiIzvornikNaPovrsini(iNecitljiv, "o-i3", "objava-b", t3) {
		t.Error("nečitljiv izvornik mora se preskočiti pri usklađivanju")
	}
	if !istiIzvornikNaPovrsini(iUrudzbaA, "o-i2", "klasa-1", t2) {
		t.Error("isti izvornik na površini nije prepoznat")
	}
	if istiIzvornikNaPovrsini(iUrudzbaA, "o-i3", "objava-b", t3) {
		t.Error("različit izvornik krivo je prepoznat kao isti")
	}
}

// Zaštita brisanja verzija čuva prikazani PDF važeće urudžbe i kad postoji
// noviji PDF druge objave; kvar čitanja vraća grešku.
func TestVerzijaNaPovrsiniIzvornikPrijaveIKvarovi(t *testing.T) {
	bazaPrenesenih(t)
	r := racunalaSNacrtomPrijave(t, "ured", "teren")
	ured, teren := r[0], r[1]

	objaviNacrtNa(t, ured, 1, "%PDF-1.4 objava-u", "PDF objave ured")
	urudzbirajSPDF(t, ured, "325-01/26-01/15", "374-26-15", "%PDF-1.4 klasa-15", "PDF s klasom 15")
	objaviNacrtNa(t, teren, 2, "%PDF-1.4 objava-t", "PDF objave teren")
	uObaSmjera(t, ured, teren)

	// Pomak granice autora "ured" da provjera stigne do ProvjeriBrisanjeVerzije.
	granicaID := uuid.NewString()
	_, err := ured.rec.Record(ctxRaz, ured.db, EntityPrijaveIzvornici, granicaID, models.IzvornikLista{ListID: granicaID})
	nuzno(t, err)

	v := verzijeOd(t, ured, EntityPrijaveIzvornici, probniNacrtPrijave)
	if len(v) != 3 {
		t.Fatalf("verzija izvornika: %d, htio 3", len(v))
	}
	provjeriOdbijenoPrikazano(t, "prikazani PDF važeće urudžbe", obrisiSProvjerom(t, ured, v[1]))
	if prikazanaVerzija(t, ured, EntityPrijaveIzvornici, probniNacrtPrijave, v[2]) {
		t.Error("neprikazani PDF druge objave vodi se kao prikazan")
	}
	nuzno(t, obrisiSProvjerom(t, ured, v[0]))
	ocekujPrijavuIIzvornik(t, ured, "325-01/26-01/15", "374-26-15", models.PrijavaObjavljena, "PDF s klasom 15", "%PDF-1.4 klasa-15")

	// Prazna povijest izvornika: nije na površini i bez greške.
	tx, err := ured.db.BeginTx(ctxRaz, nil)
	nuzno(t, err)
	if ima, err := VerzijaNaPovrsiniTx(ctxRaz, tx, ledger.Version{Entity: EntityPrijaveIzvornici, EntityID: "nema", VersionID: "v0"}); err != nil || ima {
		t.Errorf("prazna povijest izvornika: ima=%v err=%v", ima, err)
	}
	// Redak na površini bez verzija u knjizi: usklađivanje ne dira ništa.
	_, err = tx.Exec(`INSERT INTO prijave_izvornici (prijava_id, otisak, bajtova, vrsta, sazetak, updated_at) VALUES ('bez-verzije', 'o', 1, 'application/pdf', 's', ?)`, time.Now().UTC())
	nuzno(t, err)
	if err := uskladiIzvornikPrijave(ctxRaz, tx, "bez-verzije"); err != nil {
		t.Errorf("usklađivanje bez verzija u knjizi: %v", err)
	}
	nuzno(t, tx.Rollback())

	// Kvar čitanja (prekinut kontekst) vraća grešku na svim ulazima.
	prekinuto, prekini := context.WithCancel(ctxRaz)
	prekini()
	if _, _, err := izvornikPrijaveZaPovrsinu(prekinuto, ured.rec, ledger.Version{Entity: EntityPrijaveIzvornici, EntityID: probniNacrtPrijave}); err == nil {
		t.Error("izvornikPrijaveZaPovrsinu nije vratio grešku za prekinut kontekst")
	}
	txK, err := ured.db.BeginTx(ctxRaz, nil)
	nuzno(t, err)
	if err := ProvjeriBrisanjeVerzije(prekinuto, txK, ledger.Version{Entity: EntityPrijaveIzvornici, EntityID: probniNacrtPrijave, VersionID: v[1]}); err == nil || errors.Is(err, ErrVerzijaNaPovrsini) {
		t.Errorf("ProvjeriBrisanjeVerzije prekinut kontekst: %v", err)
	}
	if err := uskladiIzvornikPrijave(prekinuto, txK, probniNacrtPrijave); err == nil {
		t.Error("uskladiIzvornikPrijave nije vratio grešku za prekinut kontekst")
	}
	// Kvar čitanja knjige nakon što je redak izvornika pročitan.
	_, err = txK.Exec(`DROP TABLE record_versions`)
	nuzno(t, err)
	if err := uskladiIzvornikPrijave(ctxRaz, txK, probniNacrtPrijave); err == nil {
		t.Error("uskladiIzvornikPrijave nije vratio grešku bez tablice record_versions")
	}
	nuzno(t, txK.Rollback())
}
