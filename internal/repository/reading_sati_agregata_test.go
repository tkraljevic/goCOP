package repository

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"gocop/internal/db"
	"gocop/internal/models"
)

// Sati rada četvrtog agregata i dalje (models.Reading.AgHoursDalje) stoje u
// jednom stupcu i jednom polju, koje stariji program ne zna.

// ocitanjeCrpne je očitanje crpne stanice s vodostajem i satima rada
func ocitanjeCrpne(sati ...*int) *models.Reading {
	rd := &models.Reading{StructureID: csBezdolje, MeasuredAt: kadPreko.UTC(), LevelCm: new(140),
		StructureState: models.StructureStateIdle, Source: models.ReadingSourceManual}
	rd.PostaviSateAgregata(sati)
	return rd
}

// opisSati su sati očitanja id na računalu, kako ih vidi povijest očitanja
func opisSati(t *testing.T, o *okolinaPreko, rd *models.Reading) string {
	t.Helper()
	got, err := o.repo.Get(ctxRaz, rd.ID)
	nuzno(t, err)
	if got == nil {
		t.Fatal("očitanja nema")
	}
	return got.OpisSatiAgregata()
}

// zadnjiZapis je sadržaj zadnje verzije očitanja u knjizi
func zadnjiZapis(t *testing.T, o *okolinaPreko, rd *models.Reading) string {
	t.Helper()
	v, err := o.rec.Latest(ctxRaz, EntityReadings, rd.ID.String())
	nuzno(t, err)
	return string(v.Payload)
}

// Sati svih agregata sačuvaju se pri upisu i izmjeni, s praznim mjestom u
// sredini, i stižu na drugo računalo. Obrisani odlaze i ondje, a prazna
// mjesta na kraju ne ulaze ni u bazu ni u zapis koji putuje.
func TestSatiSvihAgregataUpisIRazmjena(t *testing.T) {
	a, b := novaOkolinaPreko(t, "cop-a"), novaOkolinaPreko(t, "cop-b")
	rd := ocitanjeCrpne(new(12), nil, new(3), nil, new(7), nil)
	nuzno(t, a.repo.Create(ctxRaz, rd))
	for _, k := range []struct {
		opis, zelim, stupac string
		sati                []*int
	}{
		{opis: "upis", zelim: "12/—/3/—/7", stupac: "[null,7]"},
		{opis: "dodan četvrti", sati: []*int{new(12), nil, new(3), new(0), new(7)}, zelim: "12/—/3/0/7", stupac: "[0,7]"},
		{opis: "obrisani", sati: []*int{new(12)}, zelim: "12", stupac: ""},
	} {
		if k.sati != nil {
			rd.PostaviSateAgregata(k.sati)
			nuzno(t, a.repo.Update(ctxRaz, rd))
		}
		a.posalji(t, b.cvorZaRazmjenu, "")
		for ime, o := range map[string]*okolinaPreko{"ovdje": a, "drugdje": b} {
			if got := opisSati(t, o, rd); got != k.zelim {
				t.Errorf("%s, %s: %q, želim %q", k.opis, ime, got, k.zelim)
			}
			var stupac string
			nuzno(t, o.db.QueryRow(`SELECT ag_hours_dalje FROM readings WHERE id = ?`, rd.ID.String()).Scan(&stupac))
			if stupac != k.stupac {
				t.Errorf("%s, %s: u bazi %q, želim %q", k.opis, ime, stupac, k.stupac)
			}
		}
	}
	if z := zadnjiZapis(t, a, rd); strings.Contains(z, "ag_hours_dalje") {
		t.Errorf("prazni sati ostali u zapisu koji putuje: %s", z)
	}
}

// ocitanjeStarogPrograma je očitanje kakvo zapisuje program koji ne zna za
// sate četvrtog agregata: ista polja, bez AgHoursDalje
func ocitanjeStarogPrograma(t *testing.T, rd *models.Reading) any {
	t.Helper()
	var polja []reflect.StructField
	for _, f := range reflect.VisibleFields(reflect.TypeFor[models.Reading]()) {
		if f.Name != "AgHoursDalje" {
			polja = append(polja, f)
		}
	}
	staro := reflect.New(reflect.StructOf(polja))
	b, err := json.Marshal(rd)
	nuzno(t, err)
	nuzno(t, json.Unmarshal(b, staro.Interface()))
	return staro.Interface()
}

// naStaromProgramu makne s površine ono što stariji program nema. Primljena
// verzija ostaje cijela u knjizi, kao i kad ju je primio stariji program.
func naStaromProgramu(t *testing.T, o *okolinaPreko) {
	t.Helper()
	_, err := o.db.Exec(`ALTER TABLE readings DROP COLUMN ag_hours_dalje`)
	nuzno(t, err)
}

// Računalo na starijem programu ispravi očitanje sa satima četvrtog agregata.
// Knjiga sate sačuva, pa ih novije računalo i dalje ima, a ovo ih pokaže čim
// se nadogradi.
func TestStarijiProgramCuvaSateCetvrtogAgregata(t *testing.T) {
	novi, stari := novaOkolinaPreko(t, "cop-novi"), novaOkolinaPreko(t, "cop-stari")
	rd := ocitanjeCrpne(new(12), nil, nil, new(7))
	nuzno(t, novi.repo.Create(ctxRaz, rd))
	novi.posalji(t, stari.cvorZaRazmjenu, "")
	stari.do = zadnjaVerzijaCvora(t, &cvor{db: stari.db})

	// izmjena na starijem programu: napomena i prvi agregat
	izmjena, err := stari.repo.Get(ctxRaz, rd.ID)
	nuzno(t, err)
	naStaromProgramu(t, stari)
	izmjena.Note, izmjena.AgHours1 = "ispravljeno", new(13)
	tx, err := stari.db.Begin()
	nuzno(t, err)
	_, err = tx.Exec(`UPDATE readings SET note = 'ispravljeno', ag_hours_1 = 13 WHERE id = ?`, rd.ID.String())
	nuzno(t, err)
	_, err = stari.rec.RecordIn(ctxRaz, tx, readingChannel(ctxRaz, tx, rd), EntityReadings, rd.ID.String(), ocitanjeStarogPrograma(t, izmjena))
	nuzno(t, err)
	nuzno(t, tx.Commit())

	stari.posalji(t, novi.cvorZaRazmjenu, "")
	if got := opisSati(t, novi, rd); got != "13/—/—/7" {
		t.Errorf("poslije ispravka na starijem računalu ovdje piše %q", got)
	}
	nuzno(t, db.InitSchema(stari.db))
	if got := opisSati(t, stari, rd); got != "13/—/—/7" {
		t.Errorf("poslije nadogradnje starijeg računala ondje piše %q", got)
	}
}

// Računalo je očitanje primilo dok je bilo na starijem programu i ima samo tu
// jednu verziju, pa je obnova površine ne ponavlja. Sate četvrtog agregata
// nadogradnja uzme iz knjige, bez nove verzije, i iduća izmjena ih čuva.
func TestNadogradnjaVracaSateCetvrtogAgregata(t *testing.T) {
	a, b := novaOkolinaPreko(t, "cop-a"), novaOkolinaPreko(t, "cop-b")
	rd := ocitanjeCrpne(new(12), nil, nil, new(7))
	nuzno(t, a.repo.Create(ctxRaz, rd))
	a.posalji(t, b.cvorZaRazmjenu, "")
	naStaromProgramu(t, b)
	prije := zadnjaVerzijaCvora(t, &cvor{db: b.db})

	nuzno(t, db.InitSchema(b.db))
	if got := opisSati(t, b, rd); got != "12/—/—/7" {
		t.Errorf("poslije nadogradnje piše %q", got)
	}
	if poslije := zadnjaVerzijaCvora(t, &cvor{db: b.db}); poslije != prije {
		t.Errorf("nadogradnja je napisala novu verziju %s", poslije)
	}
	if o, err := ObnoviPovrsinu(ctxRaz, b.db, b.rec); err != nil || !praznaObnova(o) {
		t.Errorf("površina ne odgovara knjizi: %+v %v", o, err)
	}

	izmjena, err := b.repo.Get(ctxRaz, rd.ID)
	nuzno(t, err)
	izmjena.Note = "ispravljeno"
	nuzno(t, b.repo.Update(ctxRaz, izmjena))
	if z := zadnjiZapis(t, b, rd); !strings.Contains(z, `"ag_hours_dalje":[7]`) {
		t.Errorf("izmjena napomene izgubila je sate četvrtog agregata: %s", z)
	}
}

// Nečitljivi sati u bazi su greška, a ne prazno: inače bi ih iduće spremanje
// očitanja obrisalo
func TestNecitljiviSatiAgregata(t *testing.T) {
	o := novaOkolinaPreko(t, "cop-a")
	rd := ocitanjeCrpne(new(12))
	nuzno(t, o.repo.Create(ctxRaz, rd))
	_, err := o.db.Exec(`UPDATE readings SET ag_hours_dalje = '[7' WHERE id = ?`, rd.ID.String())
	nuzno(t, err)
	if _, err := o.repo.Get(ctxRaz, rd.ID); err == nil || !strings.Contains(err.Error(), "sati rada agregata") {
		t.Errorf("nečitljivi sati: %v", err)
	}
}
