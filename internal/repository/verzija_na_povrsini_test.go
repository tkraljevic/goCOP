package repository

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/peers"
)

func obrisiSProvjerom(t *testing.T, c *cvor, vid string) error {
	t.Helper()
	return c.rec.DeleteVersionUz(ctxRaz, vid, func(tx *sql.Tx, v ledger.Version) error {
		return ProvjeriBrisanjeVerzije(ctxRaz, tx, v)
	})
}

func provjeriOdbijenoPrikazano(t *testing.T, ime string, err error) {
	t.Helper()
	if !errors.Is(err, ErrVerzijaNaPovrsini) || !errors.Is(err, ledger.ErrVazecaVerzija) {
		t.Errorf("%s: očekivan ErrVerzijaNaPovrsini, dobiveno %v", ime, err)
	}
	if err != nil && !strings.Contains(err.Error(), "prikazuje") {
		t.Errorf("%s: poruka ne kaže zašto: %q", ime, err.Error())
	}
}

// Akt: ovjerena verzija uz noviji nacrt, verzija s poništenjem ili zamjenom
// skena koja ulazi u spojeni akt i druga ovjera s drugim kodom ovjere ne smiju
// se obrisati; stari nacrt i potpuno zamijenjena verzija iste ovjere smiju.
func TestVerzijaNaPovrsiniAkt(t *testing.T) {
	c := noviCvor(t, "ured")
	drugi := ledger.New(c.db, "teren")
	id := uuid.NewString()
	dan := time.Date(2026, 10, 5, 10, 0, 0, 0, time.UTC)
	ovj := func(kod string) models.Akt {
		return models.Akt{ID: id, Sektor: "P", AreaID: 1, Broj: 1, Godina: 2026, Radnja: models.AktUspostava,
			Stupanj: models.PhasePrep, Status: models.AktOvjeren, OvjeraKod: kod, Vrijedi: dan}
	}
	nacrt := models.Akt{ID: id, Sektor: "P", AreaID: 1, Godina: 2026, Radnja: models.AktUspostava, Stupanj: models.PhasePrep, Status: models.AktNacrt, Vrijedi: dan}

	vNacrt1, err := c.rec.Record(ctxRaz, c.db, EntityAkti, id, nacrt)
	nuzno(t, err)
	// Druga ovjera s kodom K0
	vDrugaOvjera, err := c.rec.Record(ctxRaz, c.db, EntityAkti, id, ovj("K0"))
	nuzno(t, err)
	// Ovjera s kodom K1: osnovna (vK1Stara), pa poništenje (vK1Storno), pa zamjena skena bez storna (vK1Zamjena)
	vK1Stara, err := c.rec.Record(ctxRaz, c.db, EntityAkti, id, ovj("K1"))
	nuzno(t, err)
	sStornom := ovj("K1")
	sStornom.Storno = &models.StornoAkta{Razlog: "krivo", Ponistio: "Ana"}
	vK1Storno, err := c.rec.Record(ctxRaz, c.db, EntityAkti, id, sStornom)
	nuzno(t, err)
	sZamjenom := ovj("K1")
	sZamjenom.ZamjeneSkena = []models.ZamjenaSkena{{StariSazetak: "a", NoviSazetak: "b", Razlog: "čitljiviji"}}
	vK1Zamjena, err := c.rec.Record(ctxRaz, c.db, EntityAkti, id, sZamjenom)
	nuzno(t, err)
	// Noviji nacrt s drugog čvora koji nije znao za ovjeru
	_, err = drugi.Record(ctxRaz, c.db, EntityAkti, id, nacrt)
	nuzno(t, err)
	// Pomak granice autora "ured"
	_, err = c.rec.Record(ctxRaz, c.db, EntityAkti, uuid.NewString(), models.Akt{ID: "x", Status: models.AktNacrt})
	nuzno(t, err)

	provjeriOdbijenoPrikazano(t, "glavna ovjerena verzija", obrisiSProvjerom(t, c, vK1Zamjena))
	provjeriOdbijenoPrikazano(t, "verzija koja nosi storno", obrisiSProvjerom(t, c, vK1Storno))
	provjeriOdbijenoPrikazano(t, "druga ovjera (drugi kod)", obrisiSProvjerom(t, c, vDrugaOvjera))

	// Stari nacrt i zamijenjena ranija verzija iste ovjere smiju se obrisati
	nuzno(t, obrisiSProvjerom(t, c, vNacrt1))
	nuzno(t, obrisiSProvjerom(t, c, vK1Stara))

	// Verzija s drugom oznakom u sadržaju nije na površini
	vTudja, err := c.rec.Record(ctxRaz, c.db, EntityAkti, id, models.Akt{ID: "drugi-id", Status: models.AktOvjeren, OvjeraKod: "K9"})
	nuzno(t, err)
	_, err = c.rec.Record(ctxRaz, c.db, EntityAkti, id, nacrt)
	nuzno(t, err)
	_, err = c.rec.Record(ctxRaz, c.db, EntityAkti, uuid.NewString(), models.Akt{ID: "y", Status: models.AktNacrt})
	nuzno(t, err)
	nuzno(t, obrisiSProvjerom(t, c, vTudja))
}

// Dnevnik COP-a, list, upis i dežurstvo: ovjerena verzija dnevnika i zadnja
// živa verzija djece ovjerenog dnevnika uz brisanje bez ovjere ne smiju se
// obrisati; neovjereni list i starije verzije smiju.
func TestVerzijaNaPovrsiniDnevnikIDjeca(t *testing.T) {
	c := noviCvor(t, "ured")
	drugi := ledger.New(c.db, "teren")
	jID := uuid.NewString()
	dan := time.Date(2026, 10, 5, 0, 0, 0, 0, models.Zagreb)
	ovjera := time.Date(2026, 10, 6, 12, 0, 0, 0, time.UTC)

	j := models.Journal{ID: jID, CentarSektor: "P", Kind: models.JournalKindDefense, Year: 2026, StartedAt: &dan}
	vJStari, err := c.rec.Record(ctxRaz, c.db, EntityJournals, jID, j)
	nuzno(t, err)
	jOvj := j
	jOvj.ZakljucioID, jOvj.Zakljucio, jOvj.ZakljucenoAt = "u1", "Ivo Ivić", &ovjera
	vJOvj, err := c.rec.Record(ctxRaz, c.db, EntityJournals, jID, jOvj)
	nuzno(t, err)
	_, err = drugi.Record(ctxRaz, c.db, EntityJournals, jID, j)
	nuzno(t, err)

	// List ovjerenog dnevnika + brisanje bez ovjere
	shID := uuid.NewString()
	sh := models.JournalSheet{ID: shID, JournalID: jID, Date: dan}
	vShStari, err := c.rec.Record(ctxRaz, c.db, EntityJournalSheets, shID, sh)
	nuzno(t, err)
	sh.Label = "A"
	vShZivi, err := c.rec.Record(ctxRaz, c.db, EntityJournalSheets, shID, sh)
	nuzno(t, err)
	_, err = drugi.Archive(ctxRaz, c.db, EntityJournalSheets, shID, sh)
	nuzno(t, err)

	// Živi upis (nije arhiviran, ali novija verzija nosi tuđi ID -> živi je prikazan!)
	eID := uuid.NewString()
	e := models.JournalEntry{ID: eID, JournalID: jID, Date: dan, Text: "pravi"}
	vEZivi, err := c.rec.Record(ctxRaz, c.db, EntityJournalEntries, eID, e)
	nuzno(t, err)
	_, err = drugi.Record(ctxRaz, c.db, EntityJournalEntries, eID, models.JournalEntry{ID: "tudji-id", JournalID: jID})
	nuzno(t, err)

	// Pomak granice autora
	_, err = c.rec.Record(ctxRaz, c.db, EntityJournals, uuid.NewString(), models.Journal{ID: "granica"})
	nuzno(t, err)

	provjeriOdbijenoPrikazano(t, "ovjereni dnevnik", obrisiSProvjerom(t, c, vJOvj))
	provjeriOdbijenoPrikazano(t, "živi list ovjerenog dnevnika", obrisiSProvjerom(t, c, vShZivi))
	provjeriOdbijenoPrikazano(t, "živi upis uz noviju verziju tuđe oznake", obrisiSProvjerom(t, c, vEZivi))
	nuzno(t, obrisiSProvjerom(t, c, vJStari))
	nuzno(t, obrisiSProvjerom(t, c, vShStari))
}

// Opoziv: živa valjana verzija opoziva ostaje na površini i kad iza nje stoji
// arhivirana ili neispravna verzija, pa se ne smije obrisati; starija valjana
// verzija zamijenjena novijom valjanom smije.
func TestVerzijaNaPovrsiniOpoziv(t *testing.T) {
	c := noviCvor(t, "ured")
	drugi := ledger.New(c.db, "teren")
	op := opozivProbe("cvor-x", "kljuc-x")
	id := op.ID

	vStari, err := c.rec.Record(ctxRaz, c.db, peers.EntityOpozivi, id, op)
	nuzno(t, err)
	vVazeci, err := c.rec.Record(ctxRaz, c.db, peers.EntityOpozivi, id, op)
	nuzno(t, err)
	_, err = drugi.Archive(ctxRaz, c.db, peers.EntityOpozivi, id, op)
	nuzno(t, err)
	_, err = c.rec.Record(ctxRaz, c.db, peers.EntityOpozivi, uuid.NewString(), op)
	nuzno(t, err)

	provjeriOdbijenoPrikazano(t, "važeći opoziv uz arhiviranu verziju", obrisiSProvjerom(t, c, vVazeci))
	nuzno(t, obrisiSProvjerom(t, c, vStari))

	// Samo neispravna/arhivirana verzija opoziva -> nijedna se ne prikazuje
	idLos := "opoziv-los"
	vLos, err := c.rec.Record(ctxRaz, c.db, peers.EntityOpozivi, idLos, peers.Opoziv{ID: idLos})
	nuzno(t, err)
	_, err = drugi.Archive(ctxRaz, c.db, peers.EntityOpozivi, idLos, peers.Opoziv{ID: idLos})
	nuzno(t, err)
	_, err = c.rec.Record(ctxRaz, c.db, peers.EntityOpozivi, uuid.NewString(), op)
	nuzno(t, err)
	nuzno(t, obrisiSProvjerom(t, c, vLos))
}

// Dnevni list vodočuvara slaže se iz cijele povijesti: predan list uz noviji
// nacrt drugog čvora i verzija s bilješkom rukovoditelja koja ulazi u spojeni
// list ne smiju se obrisati; stari nacrt istog čvora koji je zamijenjen smije.
func TestVerzijaNaPovrsiniVodocuvar(t *testing.T) {
	c := noviCvor(t, "ured")
	drugi := ledger.New(c.db, "teren")
	dan := time.Date(2026, 10, 5, 0, 0, 0, 0, models.Zagreb)
	id := models.IDListaVodocuvara("vod-1", dan)
	predano := time.Date(2026, 10, 5, 16, 0, 0, 0, time.UTC)
	napisano := dan.Add(8 * time.Hour)

	lNacrt1 := models.VodocuvarskiList{ID: id, UserID: "vod-1", Sektor: "P", AreaID: 1, Datum: dan, Opis: "prvi nacrt", NapisanoAt: &napisano}
	vNacrt1, err := c.rec.Record(ctxRaz, c.db, EntityVodocuvarski, id, lNacrt1)
	nuzno(t, err)
	lPredan := lNacrt1
	lPredan.Opis, lPredan.PredanoAt = "predani tekst", &predano
	vPredan, err := c.rec.Record(ctxRaz, c.db, EntityVodocuvarski, id, lPredan)
	nuzno(t, err)
	// Bilješka rukovoditelja s drugog čvora (u nacrtu, bez predaje)
	lSUpisom := models.VodocuvarskiList{ID: id, UserID: "vod-1", Sektor: "P", AreaID: 1, Datum: dan,
		Upisi: []models.UpisRukovoditelja{{UserID: "r1", Ime: "Ana", Kad: predano.Add(time.Minute), Tekst: "provjeriti ustavu"}}}
	vSUpisom, err := drugi.Record(ctxRaz, c.db, EntityVodocuvarski, id, lSUpisom)
	nuzno(t, err)
	// Noviji nacrt s trećeg čvora
	treci := ledger.New(c.db, "treci")
	_, err = treci.Record(ctxRaz, c.db, EntityVodocuvarski, id, models.VodocuvarskiList{ID: id, UserID: "vod-1", Sektor: "P", AreaID: 1, Datum: dan, Opis: "kasni nacrt"})
	nuzno(t, err)
	// Pomak granice autora
	_, err = c.rec.Record(ctxRaz, c.db, EntityVodocuvarski, uuid.NewString(), models.VodocuvarskiList{ID: "g1"})
	nuzno(t, err)
	_, err = drugi.Record(ctxRaz, c.db, EntityVodocuvarski, uuid.NewString(), models.VodocuvarskiList{ID: "g2"})
	nuzno(t, err)

	provjeriOdbijenoPrikazano(t, "predani list uz noviji nacrt", obrisiSProvjerom(t, c, vPredan))
	provjeriOdbijenoPrikazano(t, "verzija s upisom rukovoditelja", obrisiSProvjerom(t, c, vSUpisom))
	// Stari nacrt istog čvora pokriven je predanim listom -> smije se obrisati
	nuzno(t, obrisiSProvjerom(t, c, vNacrt1))
}

// Ostali entiteti (npr. očitanja): živa verzija iza koje je novija s tuđom
// oznakom u sadržaju ne smije se obrisati; stara zamijenjena verzija smije.
// Kvar čitanja knjige vraća grešku.
func TestVerzijaNaPovrsiniOstaliIKvarovi(t *testing.T) {
	c := noviCvor(t, "ured")
	drugi := ledger.New(c.db, "teren")
	rID := uuid.New()
	vStara, err := c.rec.Record(ctxRaz, c.db, EntityReadings, rID.String(), models.Reading{ID: rID, StationID: "s1"})
	nuzno(t, err)
	vPrava, err := c.rec.Record(ctxRaz, c.db, EntityReadings, rID.String(), models.Reading{ID: rID, StationID: "s1", Note: "sad"})
	nuzno(t, err)
	_, err = drugi.Record(ctxRaz, c.db, EntityReadings, rID.String(), models.Reading{ID: uuid.New(), StationID: "s1"})
	nuzno(t, err)
	_, err = c.rec.Record(ctxRaz, c.db, EntityReadings, uuid.NewString(), models.Reading{ID: uuid.New()})
	nuzno(t, err)

	provjeriOdbijenoPrikazano(t, "zadnja s istom oznakom", obrisiSProvjerom(t, c, vPrava))
	nuzno(t, obrisiSProvjerom(t, c, vStara))

	// Prazna povijest za sve grane i kvar čitanja knjige
	tx, err := c.db.BeginTx(ctxRaz, nil)
	nuzno(t, err)
	for _, ent := range []string{EntityAkti, EntityJournals, EntityJournalSheets, EntityJournalEntries, EntityPrijave, entitetOpozivi, EntityVodocuvarski, EntityReadings, EntityOdbacena} {
		if ima, err := VerzijaNaPovrsiniTx(ctxRaz, tx, ledger.Version{Entity: ent, EntityID: "nema", VersionID: "v0"}); err != nil || ima {
			t.Errorf("%s prazna povijest: ima=%v err=%v", ent, ima, err)
		}
	}
	nuzno(t, tx.Rollback())

	// Kvar čitanja baze u svim granama
	prekinuto, prekini := context.WithCancel(ctxRaz)
	prekini()
	txK, err := c.db.BeginTx(ctxRaz, nil)
	nuzno(t, err)
	for _, ent := range []string{EntityAkti, EntityJournals, EntityJournalSheets, EntityJournalEntries, EntityPrijave, entitetOpozivi, EntityVodocuvarski, EntityReadings, EntityOdbacena} {
		if err := ProvjeriBrisanjeVerzije(prekinuto, txK, ledger.Version{Entity: ent, EntityID: "x", VersionID: "v0"}); err == nil || errors.Is(err, ErrVerzijaNaPovrsini) {
			t.Errorf("%s prekinut kontekst: %v", ent, err)
		}
	}
	nuzno(t, txK.Rollback())
	// Normalna (neprekinuta) provjera na arhiviranom djetetu bez dnevnika
	jID := uuid.NewString()
	eID := uuid.NewString()
	_, err = c.rec.Archive(ctxRaz, c.db, EntityJournalEntries, eID, models.JournalEntry{ID: eID, JournalID: jID})
	nuzno(t, err)
	txE, err := c.db.BeginTx(ctxRaz, nil)
	nuzno(t, err)
	defer txE.Rollback()
	if ima, err := dijeteDnevnikaNaPovrsini(ctxRaz, txE, ledger.Version{Entity: EntityJournalEntries, EntityID: eID, VersionID: "v0"}); err != nil || ima {
		t.Errorf("arhivirano dijete bez dnevnika: ima=%v err=%v", ima, err)
	}
	if zadnjaDrugeOvjere(nil, ledger.Version{Payload: []byte(`{"status":"OVJEREN","ovjera_kod":"K1"}`)}) {
		t.Error("prazna povijest ne smije dati zadnjaDrugeOvjere=true")
	}
}

// Zapis bez posebnog pravila: na površini je zadnja verzija dok je živa, a
// kad je zadnja brisanje, nije nijedna.
func TestVerzijaNaPovrsiniZapisBezPravila(t *testing.T) {
	c := noviCvor(t, "ured")
	zapis := models.OdbacenaVrijednost{ID: uuid.NewString()}
	vStara, err := c.rec.Record(ctxRaz, c.db, EntityOdbacena, zapis.ID, zapis)
	nuzno(t, err)
	vZadnja, err := c.rec.Record(ctxRaz, c.db, EntityOdbacena, zapis.ID, zapis)
	nuzno(t, err)

	prikazuje := func(ime, verzija string, zelim bool) {
		t.Helper()
		tx, err := c.db.BeginTx(ctxRaz, nil)
		nuzno(t, err)
		ima, err := VerzijaNaPovrsiniTx(ctxRaz, tx, ledger.Version{Entity: EntityOdbacena, EntityID: zapis.ID, VersionID: verzija})
		nuzno(t, err)
		nuzno(t, tx.Rollback())
		if ima != zelim {
			t.Errorf("%s: prikazuje se %v, očekivano %v", ime, ima, zelim)
		}
	}
	prikazuje("starija verzija", vStara, false)
	prikazuje("zadnja verzija", vZadnja, true)
	vBrisanje, err := c.rec.Archive(ctxRaz, c.db, EntityOdbacena, zapis.ID, zapis)
	nuzno(t, err)
	prikazuje("zadnja prije brisanja", vZadnja, false)
	prikazuje("brisanje", vBrisanje, false)
}
