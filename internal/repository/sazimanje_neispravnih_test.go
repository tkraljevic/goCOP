package repository

import (
	"context"
	"strings"
	"testing"
	"time"

	"gocop/internal/ledger"
	"gocop/internal/models"
)

// Sažimanje ne briše zadnju ispravnu verziju zapisa kojem je iza nje
// neispravna, a ostalima i dalje briše zamijenjene.
func TestSazimanjeCuvaZadnjuIspravnu(t *testing.T) {
	c := noviCvor(t, "ured")
	davno := time.Now().AddDate(-1, 0, 0)
	datum := time.Date(2026, 3, 14, 0, 0, 0, 0, time.UTC)
	const list, izvornik, obrisan, drugi, bezVremena = "01900000-0000-7000-8000-00000000d001", "01900000-0000-7000-8000-00000000d002", "01900000-0000-7000-8000-00000000d003",
		"01900000-0000-7000-8000-00000000d004", "01900000-0000-7000-8000-00000000d005"
	verzije := map[string]string{}
	dodaj := func(ime, entitet, id string, sadrzaj any, kriva bool) {
		t.Helper()
		v := verzijaZa(t, entitet, id, noviVid(t), sadrzaj)
		v.CreatedAt = davno
		if kriva {
			v.Payload, _ = sNemogucimVremenima(t, v.Payload)
		}
		verzije[ime] = v.VersionID
		samoUKnjigu(t, c, []ledger.Version{v})
	}
	zadatak := func(naziv string) models.Zadatak {
		return models.Zadatak{ID: "z-" + naziv, ZadanoAt: davno, UpdatedAt: davno}
	}
	dodaj("vrijeme: ispravna", EntityZadaci, "z-a", zadatak("a"), false)
	dodaj("vrijeme: neispravna", EntityZadaci, "z-a", zadatak("a"), true)
	dodaj("oznaka: ispravna", EntityZadaci, "z-b", zadatak("b"), false)
	dodaj("oznaka: neispravna", EntityZadaci, "z-b", zadatak("druga"), false)
	dodaj("list: ispravan", EntityVodocuvarski, list, models.VodocuvarskiList{ID: list, UserID: "osoba-1", Datum: datum}, false)
	dodaj("list: neispravan", EntityVodocuvarski, list, models.VodocuvarskiList{ID: list, UserID: "osoba-1", Datum: datum}, true)
	dodaj("izvornik: ispravan", EntityVodocuvarskiIzvornici, izvornik, models.IzvornikLista{ListID: izvornik, UpdatedAt: davno}, false)
	dodaj("izvornik: neispravan", EntityVodocuvarskiIzvornici, izvornik, models.IzvornikLista{ListID: "drugi", UpdatedAt: davno}, false)
	tudj := models.VodocuvarskiList{ID: models.IDListaVodocuvara("osoba-2", datum), UserID: "osoba-2", Datum: datum}
	dodaj("drugi list: ispravan", EntityVodocuvarski, drugi, models.VodocuvarskiList{ID: drugi, UserID: "osoba-1", Datum: datum}, false)
	dodaj("drugi list: neispravan", EntityVodocuvarski, drugi, tudj, false)
	dodaj("vrijeme izvornika: ispravan", EntityVodocuvarskiIzvornici, bezVremena, models.IzvornikLista{ListID: bezVremena, UpdatedAt: davno}, false)
	dodaj("vrijeme izvornika: neispravan", EntityVodocuvarskiIzvornici, bezVremena, models.IzvornikLista{ListID: bezVremena, UpdatedAt: davno}, true)
	dodaj("zamijenjena", EntityZadaci, "z-c", zadatak("c"), false)
	dodaj("zadnja", EntityZadaci, "z-c", zadatak("c"), false)

	// iza neispravne stoji i verzija nečitljivog vremena nastanka
	dodaj("nastanak: ispravna", EntityZadaci, "z-d", zadatak("d"), false)
	dodaj("nastanak: neispravna", EntityZadaci, "z-d", zadatak("d"), true)
	izravnoUKnjigu(t, c.db, sNemogucimNastankom(t, verzijaZa(t, EntityZadaci, "z-d", noviVid(t), zadatak("d"))))
	// brisanje vrijedi i uz neispravan sadržaj, pa se obrisan nacrt sažima
	nacrt := models.VodocuvarskiList{ID: obrisan, UserID: "osoba-1", Datum: datum}
	dodaj("zamijenjena obrisanim", EntityVodocuvarski, obrisan, nacrt, false)
	spomenik := spomenikOd(verzijaZa(t, EntityVodocuvarski, obrisan, noviVid(t), nacrt))
	spomenik.Payload, _ = sNemogucimVremenima(t, spomenik.Payload)
	samoUKnjigu(t, c, []ledger.Version{spomenik})

	n, err := SazmiKnjigu(ctxRaz, c.db, c.rec, time.Now())
	if err != nil || n != 2 {
		t.Errorf("obrisano %d verzija (%v), očekivane 2", n, err)
	}
	for ime, id := range verzije {
		if ima := brojRedaka(t, c.db, `SELECT COUNT(*) FROM record_versions WHERE version_id = '`+id+`'`) == 1; ima == strings.HasPrefix(ime, "zamijenjena") {
			t.Errorf("%s u knjizi: %v", ime, ima)
		}
	}
}

// Ovjeren akt ostaje ovjeren i kad je iza ispravne ovjere stigla neispravna
// s istim kodom, a iza nje nacrt: pravilo čuva zadnju verziju ovjere, a to je
// neispravna.
func TestSazimanjeCuvaIspravnuOvjeru(t *testing.T) {
	baza, repo := bazaAkata(t)
	c := &cvor{db: baza, rec: repo.rec}
	davno := time.Now().AddDate(-1, 0, 0)
	pravi, _ := ovjerenAktIDrugaOznaka(t)
	a := *teret[models.Akt](t, pravi.Payload)
	a.OvjeraKod = "KOD-1"
	ovjera := verzijaZa(t, EntityAkti, a.ID, noviVid(t), a)
	neispravna := verzijaZa(t, EntityAkti, a.ID, noviVid(t), a)
	neispravna.Payload, _ = sNemogucimVremenima(t, neispravna.Payload)
	a.Status, a.OvjeraKod, a.Broj, a.Potpis = models.AktNacrt, "", 0, ""
	nacrt := verzijaZa(t, EntityAkti, a.ID, noviVid(t), a)
	paket := []ledger.Version{ovjera, neispravna, nacrt}
	for i := range paket {
		paket[i].CreatedAt = davno
	}
	primi(t, c, paket)
	if _, err := SazmiKnjigu(ctxRaz, c.db, c.rec, time.Now()); err != nil {
		t.Fatal(err)
	}
	_, err := ReplaySurface(ctxRaz, c.db, c.rec)
	nuzno(t, err)
	var status string
	nuzno(t, c.db.QueryRow(`SELECT status FROM akti WHERE id = ?`, a.ID).Scan(&status))
	if status != models.AktOvjeren {
		t.Errorf("akt nakon sažimanja i obnove površine: %q", status)
	}
}

// Kad se verzije ne daju pročitati, knjiga se ne sažima.
func TestSazimanjeStajeKadSeVerzijeNeDajuProcitati(t *testing.T) {
	c := noviCvor(t, "ured")
	z := models.Zadatak{ID: "z-a"}
	samoUKnjigu(t, c, []ledger.Version{verzijaZa(t, EntityZadaci, z.ID, noviVid(t), z), verzijaZa(t, EntityZadaci, z.ID, noviVid(t), z)})
	prekinut, odustani := context.WithCancel(ctxRaz)
	odustani()
	if _, err := zapisiSNeispravnima(prekinut, c.db); err == nil {
		t.Error("prekinuto čitanje nije javilo grešku")
	}
	_, err := c.db.Exec(`UPDATE record_versions SET archived = 'ne znam'`)
	nuzno(t, err)
	if _, err := SazmiKnjigu(ctxRaz, c.db, c.rec, time.Now().Add(time.Hour)); err == nil || !strings.Contains(err.Error(), "neispravne verzije prije sažimanja") {
		t.Errorf("sažimanje nije stalo: %v", err)
	}
	if n := verzijeUKnjizi(t, c); n != 2 {
		t.Errorf("u knjizi je %d verzija", n)
	}
}
