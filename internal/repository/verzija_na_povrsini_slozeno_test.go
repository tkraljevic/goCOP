package repository

import (
	"testing"

	"gocop/internal/models"
)

// verzijeOd su oznake svih verzija zapisa na računalu, od najstarije
func verzijeOd(t *testing.T, c *cvor, entitet, id string) []string {
	t.Helper()
	povijest, err := c.rec.History(ctxRaz, entitet, id)
	nuzno(t, err)
	out := make([]string, len(povijest))
	for i, v := range povijest {
		out[len(povijest)-1-i] = v.VersionID
	}
	return out
}

// List dnevnika slaže se iz svih verzija: potvrda upisana na jednom računalu
// prije izmjene s drugoga stoji na listu, pa se njezina verzija ne smije
// obrisati iako nije zadnja. Verzija bez koje je list isti smije.
func TestVerzijaNaPovrsiniListSDvaRacunala(t *testing.T) {
	predlozak := noviCvor(t, "predlozak")
	ured, teren := kopijaCvora(t, predlozak, "ured"), kopijaCvora(t, predlozak, "teren")
	id := programskiList(t, ured, "Proba 120 cm").ID
	izmijeni(t, ured, id, osoblje("RADNIK:3"))
	razmijeni(t, ured, teren)
	izmijeni(t, ured, id, potvrda(true, "Iva"))
	izmijeni(t, teren, id, osoblje("RADNIK:4"))
	uObaSmjera(t, ured, teren)
	prije := opisLista(t, ured, id)

	v := verzijeOd(t, ured, EntityJournalSheets, id)
	if len(v) != 4 {
		t.Fatalf("verzija lista: %d, htio 4", len(v))
	}
	provjeriOdbijenoPrikazano(t, "verzija s potvrdom", obrisiSProvjerom(t, ured, v[2]))
	nuzno(t, obrisiSProvjerom(t, ured, v[1]))
	_, err := ponovnoPokretanje(t, ured)
	nuzno(t, err)
	if poslije := opisLista(t, ured, id); poslije != prije {
		t.Errorf("list poslije brisanja viška:\n%s\nhtio\n%s", poslije, prije)
	}
}

// List kojem je čitljiva samo jedna verzija ostaje bez sadržaja kad se ona
// obriše, pa se ne briše.
func TestVerzijaNaPovrsiniJedinaCitljivaVerzijaLista(t *testing.T) {
	c := noviCvor(t, "ured")
	id := programskiList(t, c, "Proba 120 cm").ID
	jedina := verzijeOd(t, c, EntityJournalSheets, id)[0]
	_, err := c.rec.Record(ctxRaz, c.db, EntityJournalSheets, id, map[string]any{"id": id, "date": 7})
	nuzno(t, err)
	provjeriOdbijenoPrikazano(t, "jedina čitljiva", obrisiSProvjerom(t, c, jedina))
}

// Objavljena prijava slaže se iz svih verzija: klasa upisana u uredu stoji na
// njoj i kad je rješenje s terena kasnije, pa se njezina verzija ne smije
// obrisati. Verzija bez koje je prijava ista, stari nacrt i verzije obrisane
// prijave smiju.
func TestVerzijaNaPovrsiniPrijava(t *testing.T) {
	r := racunalaSPrijavom(t, "ured", "teren")
	ured, teren := r[0], r[1]
	upisiKlasu(t, ured, "k-1")
	oznaciRijesenom(t, teren, "u2")
	uObaSmjera(t, ured, teren)
	prije := stanjePrijave(prijavaNa(t, ured))

	v := verzijeOd(t, ured, EntityPrijave, probnaPrijava)
	if len(v) != 3 {
		t.Fatalf("verzija prijave: %d, htio 3", len(v))
	}
	provjeriOdbijenoPrikazano(t, "verzija s klasom", obrisiSProvjerom(t, ured, v[1]))
	if !prikazanaVerzija(t, ured, EntityPrijave, probnaPrijava, v[2]) {
		t.Error("zadnja verzija ne vodi se kao prikazana")
	}
	nuzno(t, obrisiSProvjerom(t, ured, v[0]))
	ocekujPrijavu(t, ured, prije)

	nacrt := models.PrijavaSTerena{ID: "nacrt-proba", Status: models.PrijavaNacrt}
	stari, err := ured.rec.Record(ctxRaz, ured.db, EntityPrijave, nacrt.ID, nacrt)
	nuzno(t, err)
	nacrt.Opis = "dopunjeno"
	zadnji, err := ured.rec.Record(ctxRaz, ured.db, EntityPrijave, nacrt.ID, nacrt)
	nuzno(t, err)
	if prikazanaVerzija(t, ured, EntityPrijave, nacrt.ID, stari) || !prikazanaVerzija(t, ured, EntityPrijave, nacrt.ID, zadnji) {
		t.Error("od dva nacrta prikazan je samo zadnji")
	}

	_, err = ured.rec.Archive(ctxRaz, ured.db, EntityPrijave, probnaPrijava, prijavaNa(t, ured))
	nuzno(t, err)
	if prikazanaVerzija(t, ured, EntityPrijave, probnaPrijava, v[1]) {
		t.Error("obrisana prijava nema prikazanih verzija")
	}
}

func prikazanaVerzija(t *testing.T, c *cvor, entitet, id, verzija string) bool {
	t.Helper()
	povijest, err := c.rec.History(ctxRaz, entitet, id)
	nuzno(t, err)
	tx, err := c.db.BeginTx(ctxRaz, nil)
	nuzno(t, err)
	defer tx.Rollback()
	for _, v := range povijest {
		if v.VersionID == verzija {
			ima, err := VerzijaNaPovrsiniTx(ctxRaz, tx, v)
			nuzno(t, err)
			return ima
		}
	}
	t.Fatalf("nema verzije %s", verzija)
	return false
}
