package repository

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
)

// Redak knjige s nemogućim vremenom nastanka ne odlučuje ni u jednom upitu
// koji knjigu čita izravno: svaki odgovara kao da ga nema.

// sNemogucimNastankom je verzija s vremenom nastanka izvan godina 1–9999
func sNemogucimNastankom(t *testing.T, v ledger.Version) ledger.Version {
	t.Helper()
	kad, err := time.Parse(time.RFC3339, nemoguceVrijeme)
	nuzno(t, err)
	v.CreatedAt = kad
	return v
}

// izravnoUKnjigu upisuje retke mimo knjige, koja nemoguće vrijeme ne prima:
// takvi su u bazi mogli ostati od starijeg programa
func izravnoUKnjigu(t *testing.T, baza *sql.DB, verzije ...ledger.Version) {
	t.Helper()
	for _, v := range verzije {
		_, err := baza.Exec(`INSERT INTO record_versions (version_id, entity, entity_id, node_id, archived, payload, created_at, schema_version, channel)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`, v.VersionID, v.Entity, v.EntityID, v.NodeID, v.Archived, string(v.Payload), v.CreatedAt.UTC(), 1, v.Channel)
		nuzno(t, err)
	}
}

func spomenikOd(v ledger.Version) ledger.Version {
	v.Archived = true
	return v
}

func TestNemoguciNastanakNeBriseZapis(t *testing.T) {
	c := noviCvor(t, "ured")
	racun := uuid.New()
	izravnoUKnjigu(t, c.db,
		verzijaZa(t, EntityUsers, racun.String(), noviVid(t), map[string]string{"id": racun.String()}),
		sNemogucimNastankom(t, spomenikOd(verzijaZa(t, EntityUsers, racun.String(), noviVid(t), map[string]string{"id": racun.String()}))),
		verzijaZa(t, EntityCounties, "77", noviVid(t), models.County{ID: 77}),
		sNemogucimNastankom(t, spomenikOd(verzijaZa(t, EntityCounties, "77", noviVid(t), models.County{ID: 77}))),
		verzijaZa(t, EntitySections, "B.16.9", vid(1), models.Section{Code: "B.16.9"}),
		sNemogucimNastankom(t, spomenikOd(verzijaZa(t, EntitySections, "B.16.9", vid(5), models.Section{Code: "B.16.9"}))),
	)
	if obrisan, err := NewUserRepository(c.db, c.rec).RacunObrisan(racun); err != nil || obrisan {
		t.Errorf("račun: obrisan %v (%v)", obrisan, err)
	}
	nuzno(t, uTransakciji(t, c, func(tx *sql.Tx) error {
		if obrisan, err := zapisObrisan(ctxRaz, tx, EntityCounties, "77"); err != nil || obrisan {
			t.Errorf("županija: obrisana %v (%v)", obrisan, err)
		}
		if ima, err := imaSpomenik(ctxRaz, tx, EntityCounties, "77"); err != nil || ima {
			t.Errorf("županija: spomenik %v (%v)", ima, err)
		}
		if obrisana, err := dionicaObrisana(ctxRaz, tx, "B.16.9", vid(9)); err != nil || obrisana {
			t.Errorf("dionica po zadnjoj verziji: obrisana %v (%v)", obrisana, err)
		}
		if obrisana, err := dionicaObrisana(ctxRaz, tx, "B.16.9", vid(2)); err != nil || obrisana {
			t.Errorf("dionica nakon epizode: obrisana %v (%v)", obrisana, err)
		}
		v, err := zadnjaVerzijaTx(ctxRaz, tx, EntityCounties, "77")
		if err != nil || v.Archived {
			t.Errorf("zadnja verzija za popravak: %+v (%v)", v, err)
		}
		if p, err := povijestTx(ctxRaz, tx, EntityCounties, "77"); err != nil || len(p) != 1 {
			t.Errorf("povijest u transakciji: %d verzija (%v)", len(p), err)
		}
		if p, err := verzijeZapisaTx(ctxRaz, tx, EntityCounties, "77"); err != nil || len(p) != 1 {
			t.Errorf("verzije zapisa: %d (%v)", len(p), err)
		}
		return nil
	}))
}

func TestNemoguciNastanakDuznosti(t *testing.T) {
	c := noviCvor(t, "ured")
	repo := NewUserRepository(c.db, c.rec)
	d := vodocuvarDuznost(osnovaKorisnik, osnovaDionica)
	d.Role = models.RoleMachinist
	nuzno(t, repo.AddDuty(d))
	nuzno(t, repo.RevokeDuty(d.ID))
	prava, err := repo.PovijestZaduzenja(osnovaKorisnik)
	nuzno(t, err)
	prijasnja, err := repo.GetPastDutiesForUser(osnovaKorisnik)
	nuzno(t, err)
	kriva := *d
	kriva.Role = models.RoleWaterGuard
	izravnoUKnjigu(t, c.db, sNemogucimNastankom(t, verzijaZa(t, EntityDuties, d.ID.String(), noviVid(t), kriva)))
	daleka := verzijaZa(t, EntityDuties, d.ID.String(), noviVid(t), kriva)
	daleka.CreatedAt = time.Date(30000, 1, 1, 0, 0, 0, 0, time.UTC) // i kao tekst je iza svake današnje
	izravnoUKnjigu(t, c.db, daleka)

	if p, err := repo.PovijestZaduzenja(osnovaKorisnik); err != nil || len(p) != len(prava) {
		t.Errorf("povijest: %d verzija (%v), očekivano %d", len(p), err, len(prava))
	}
	if imao, err := repo.ImaoUlogu(osnovaKorisnik, models.RoleWaterGuard); err != nil || imao {
		t.Errorf("imao ulogu vodočuvara: %v (%v)", imao, err)
	}
	if m, err := repo.MjestaVodocuvara(); err != nil || len(m) != 0 {
		t.Errorf("mjesta vodočuvara: %v (%v)", m, err)
	}
	p, err := repo.GetPastDutiesForUser(osnovaKorisnik)
	if err != nil || len(p) != 1 || p[0].OpozvanoAt == nil || !p[0].OpozvanoAt.Equal(*prijasnja[0].OpozvanoAt) {
		t.Errorf("prijašnja zaduženja: %+v (%v), očekivano %+v", p, err, prijasnja)
	}
}

func TestNemoguciNastanakAktaIIzdavatelja(t *testing.T) {
	baza, repo := bazaAkata(t)
	c := &cvor{db: baza, rec: repo.rec}
	pravi, _ := ovjerenAktIDrugaOznaka(t)
	a := *teret[models.Akt](t, pravi.Payload)
	a.OvjeraKod = "PRAVI-KOD"
	primi(t, c, []ledger.Version{verzijaZa(t, EntityAkti, a.ID, noviVid(t), a)})
	a.OvjeraKod, a.Broj = "DRUGI-KOD", 9
	izdavatelj := func(cvor, cert string) ledger.Version {
		v := verzijaZa(t, EntityPotpisniIzdavatelji, cvor, noviVid(t), models.IzdavateljPotpisa{Cvor: cvor, Cert: []byte(cert)})
		v.NodeID = cvor
		return v
	}
	izravnoUKnjigu(t, c.db,
		sNemogucimNastankom(t, verzijaZa(t, EntityAkti, a.ID, noviVid(t), a)),
		verzijaZa(t, EntityUsers, "u-1", noviVid(t), map[string]string{"password_hash": "sazetak"}),
		sNemogucimNastankom(t, verzijaZa(t, EntityUsers, "u-1", noviVid(t), map[string]string{"password_hash": "sazetak"})),
		izdavatelj("cop-a", "pravi"),
		sNemogucimNastankom(t, izdavatelj("cop-a", "kriv")),
		sNemogucimNastankom(t, spomenikOd(izdavatelj("cop-a", "kriv"))),
	)
	if svi, err := repo.AktiIsteOznake(ctxRaz); err != nil || len(svi) != 0 {
		t.Errorf("akti s drugom ovjerom: %+v (%v)", svi, err)
	}
	for kod, n := range map[string]int{"PRAVI-KOD": 1, "DRUGI-KOD": 0} {
		if svi, err := repo.ListAkti(ctxRaz, FiltarAkata{Trazi: kod}); err != nil || len(svi) != n {
			t.Errorf("akti po kodu %s: %d (%v), očekivano %d", kod, len(svi), err, n)
		}
	}
	if od, ok, err := repo.sazetakVrijediOd(ctxRaz, "u-1", "sazetak"); err != nil || !ok || !od.IsZero() {
		t.Errorf("sažetak vrijedi od %v %v (%v)", od, ok, err)
	}
	svi, err := NewPotpisRepository(baza, repo.rec).IzdavateljiIzKnjige(ctxRaz)
	if err != nil || len(svi) != 1 || string(svi[0].Cert) != "pravi" {
		t.Errorf("izdavatelji: %+v (%v)", svi, err)
	}
}

func TestNemoguciNastanakLetveIOcitanja(t *testing.T) {
	c := noviCvor(t, "ured")
	letva := osnovaLetva.String()
	const stara, bezLetve = "01900000-0000-7000-8000-00000000b001", "01900000-0000-7000-8000-00000000b002"
	verzijaLetve := func(id, versionID, sifra string) ledger.Version {
		return verzijaZa(t, EntityStations, id, versionID, map[string]string{"id": id, "code": sifra})
	}
	r := &models.Reading{StationID: letva, MeasuredAt: vrijemePunila, LevelCm: new(100)}
	repo := NewReadingRepository(c.db, c.rec)
	nuzno(t, repo.Create(ctxRaz, r))
	izravnoUKnjigu(t, c.db,
		sNemogucimNastankom(t, verzijaLetve(letva, vid(9), "proba-letva")),
		verzijaLetve(stara, vid(1), "proba-letva"),
		sNemogucimNastankom(t, verzijaLetve(stara, vid(8), "sifra-bez-letve")),
		sNemogucimNastankom(t, verzijaLetve(bezLetve, vid(7), "proba-letva")),
		sNemogucimNastankom(t, verzijaZa(t, EntityReadings, r.ID.String(), noviVid(t), r)),
	)
	nuzno(t, uTransakciji(t, c, func(tx *sql.Tx) error {
		cilj, preskoci, err := letvaZaVerziju(ctxRaz, tx, ledger.Version{VersionID: vid(5)}, bezLetve, "proba-letva")
		if err != nil || preskoci || cilj != letva {
			t.Errorf("letva za verziju: %q, preskoči %v (%v)", cilj, preskoci, err)
		}
		for id, treba := range map[string]string{stara: letva, bezLetve: ""} {
			if ima, err := db.LetvaPoPovijestiSifara(ctxRaz, tx, id); err != nil || ima != treba {
				t.Errorf("letva po povijesti šifara %s: %q (%v), očekivano %q", id, ima, err, treba)
			}
		}
		if ovdje, err := zadnjaVerzijaOvdje(ctxRaz, tx, r.ID.String(), "ured"); err != nil || !ovdje {
			t.Errorf("zadnju verziju očitanja napisao je ured: %v (%v)", ovdje, err)
		}
		_, err = tx.Exec(`UPDATE readings SET structure_id = 'objekt', quality = 'x' WHERE id = ?`, r.ID.String())
		nuzno(t, err)
		if ids, err := ocitanjaObjekataZaPrijepis(ctxRaz, tx, "ured"); err != nil || len(ids) != 1 {
			t.Errorf("očitanja za prijepis: %v (%v)", ids, err)
		}
		return nil
	}))
}

// List i izvornik lista koji u knjizi imaju samo redak s nemogućim vremenom
// nastanka nemaju svoj zapis, pa ih površina slaže iz izvornog lista.
func TestNemoguciNastanakListaVodocuvara(t *testing.T) {
	c := noviCvor(t, "ured")
	const dvojnik = "01900000-0000-7000-8000-00000000c001"
	datum := time.Date(2026, 3, 14, 0, 0, 0, 0, time.UTC)
	l := models.VodocuvarskiList{ID: dvojnik, UserID: "osoba-1", Datum: datum}
	izravnoUKnjigu(t, c.db,
		sNemogucimNastankom(t, verzijaZa(t, EntityVodocuvarski, dvojnik, noviVid(t), l)),
		sNemogucimNastankom(t, verzijaZa(t, EntityVodocuvarskiIzvornici, dvojnik, noviVid(t), models.IzvornikLista{ListID: dvojnik})),
	)
	if imaVlastitiZapis(ctxRaz, c.db, EntityVodocuvarski, dvojnik) {
		t.Error("list ima vlastiti zapis")
	}
	nuzno(t, uTransakciji(t, c, func(tx *sql.Tx) error {
		if v, err := verzijeListaTx(ctxRaz, tx, dvojnik); err != nil || len(v) != 0 {
			t.Errorf("verzije lista: %d (%v)", len(v), err)
		}
		if v, err := verzijeIzvornikaTx(ctxRaz, tx, dvojnik); err != nil || len(v) != 0 {
			t.Errorf("verzije izvornika: %d (%v)", len(v), err)
		}
		nuzno(t, upisiDvojnika(ctxRaz, tx, dvojnik, &l))
		nuzno(t, upisiIzvornikLista(ctxRaz, tx, "izvorni", dvojnik, &verzijaIzvornika{iz: models.IzvornikLista{Otisak: "o", Vrsta: "application/pdf"}}))
		for _, upit := range []string{`SELECT COUNT(*) FROM vodocuvarski_listovi WHERE id = ?`, `SELECT COUNT(*) FROM vodocuvarski_izvornici WHERE list_id = ?`} {
			var n int
			nuzno(t, tx.QueryRow(upit, dvojnik).Scan(&n))
			if n != 1 {
				t.Errorf("%s: %d", upit, n)
			}
		}
		return nil
	}))
}

// Dijete obrisanog roditelja vraća se u zadnjoj verziji s mogućim vremenom.
func TestNemoguciNastanakDjeteta(t *testing.T) {
	c := noviCvor(t, "ured")
	opcina := verzijaZa(t, EntityMunicipalities, "802", noviVid(t), models.Municipality{ID: 802, CountyID: osnovaZupanija, Name: "Druga", Type: "OPĆINA"})
	naselje := verzijaZa(t, EntitySettlements, "5", noviVid(t), models.Settlement{ID: 5, MunicipalityID: 802, CountyID: osnovaZupanija, Name: "Naselje"})
	primi(t, c, []ledger.Version{opcina, naselje})
	brisanje := spomenikOd(opcina)
	brisanje.VersionID = noviVid(t)
	primi(t, c, []ledger.Version{brisanje})
	izravnoUKnjigu(t, c.db, sNemogucimNastankom(t, spomenikOd(verzijaZa(t, EntitySettlements, "5", noviVid(t), models.Settlement{ID: 5, MunicipalityID: 802, CountyID: osnovaZupanija}))))
	opcina.VersionID = noviVid(t)
	primi(t, c, []ledger.Version{opcina})
	if n := brojRedaka(t, c.db, `SELECT COUNT(*) FROM settlements WHERE id = 5`); n != 1 {
		t.Errorf("naselja na površini: %d", n)
	}
}

// Obnova površine zapis kojem je zadnji redak u knjizi nemoguć vraća na
// zadnju ispravnu verziju, a zapis bez ijedne ispravne ne dira.
func TestObnovaUzNemoguciNastanak(t *testing.T) {
	c := noviCvor(t, "ured")
	prva, samo := uuid.New(), uuid.New()
	ocitanje := func(id uuid.UUID, cm int) ledger.Version {
		return verzijaZa(t, EntityReadings, id.String(), noviVid(t), models.Reading{ID: id, StationID: osnovaLetva.String(), MeasuredAt: vrijemePunila, LevelCm: &cm})
	}
	ispravna := ocitanje(prva, 100)
	izravnoUKnjigu(t, c.db, ispravna, sNemogucimNastankom(t, ocitanje(prva, 200)), sNemogucimNastankom(t, ocitanje(samo, 300)))
	ids, err := zaObnovu(context.Background(), c.db, EntityReadings)
	if err != nil || len(ids) != 1 || ids[0] != ispravna.VersionID {
		t.Fatalf("za obnovu: %v (%v), očekivano %s", ids, err, ispravna.VersionID)
	}
	_, err = ObnoviPovrsinu(ctxRaz, c.db, c.rec)
	nuzno(t, err)
	if cm := vodostajNa(t, c, prva); cm != 100 {
		t.Errorf("vodostaj na površini: %d", cm)
	}
	if imaRedak(t, c, "readings", samo.String()) {
		t.Error("na površini je očitanje bez ispravne verzije")
	}
}

// Tuđa verzija s nemogućim vremenom nastanka ne oduzima ovom računalu
// očitanje objekta ni letvu: prijepis letava ide kao da je nema.
func TestNemoguciNastanakNeZaustavljaPrijepisLetava(t *testing.T) {
	a := novaOkolinaPreko(t, "a")
	rd := a.staroOcitanjeObjekta(t, 0, models.BiljeskaProcjena, "")
	for _, id := range []uuid.UUID{rd.ID, idPrekoObjekta(rd.ID, prvaStrana)} {
		v := sNemogucimNastankom(t, verzijaZa(t, EntityReadings, id.String(), noviVid(t), a.naPovrsini(t, id)))
		v.NodeID = "b"
		izravnoUKnjigu(t, a.db, v)
	}
	nuzno(t, RunFixups(ctxRaz, a.db, a.rec))
	for i, l := range a.letveObjekta(t, rd) {
		if l.vrsta != models.BiljeskaProcjena {
			t.Errorf("letva %d nije prepisana: %+v", i+1, l)
		}
	}
}
