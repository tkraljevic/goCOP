package peers

// Brisanje kanala na jednom čvoru, bez mreže: što odlazi s površine, iz
// knjige i iz spremišta, što ostaje jer je nastalo ovdje, i da pregled
// prije brisanja kaže isto što brisanje učini. Zapisi koji su „stigli s
// ureda” upisani su drugim autorom u istu bazu, kao da ih je razmjena
// donijela.

import (
	"database/sql"
	"fmt"
	"strings"
	"testing"
	"time"

	"gocop/internal/ledger"
	"gocop/internal/pretplate"
	"gocop/internal/sadrzaj"
)

// tudjaVerzija upisuje verziju zapisa kakvu je ovaj čvor primio s ureda
func tudjaVerzija(t *testing.T, s *Service, kanal, entitet, id string) {
	t.Helper()
	if _, err := ledger.New(s.db, "cop-osijek-ured").RecordIn(ctxRub, s.db, kanal, entitet, id, map[string]string{"id": id}); err != nil {
		t.Fatal(err)
	}
}

// vlastitaVerzija upisuje verziju zapisa koju je napisao ovaj čvor
func vlastitaVerzija(t *testing.T, s *Service, kanal, entitet, id string) {
	t.Helper()
	if _, err := s.rec.RecordIn(ctxRub, s.db, kanal, entitet, id, map[string]string{"id": id}); err != nil {
		t.Fatal(err)
	}
}

// obrisiKanal briše kanal i provjerava da je pregled prije brisanja rekao
// isto
func obrisiKanal(t *testing.T, s *Service, kanal string) Brisanje {
	t.Helper()
	pregled, err := s.PregledBrisanja(ctxRub, kanal)
	if err != nil {
		t.Fatalf("pregled %s: %v", kanal, err)
	}
	b, err := s.PurgeChannel(ctxRub, kanal)
	if err != nil {
		t.Fatalf("brisanje %s: %v", kanal, err)
	}
	if b != pregled {
		t.Errorf("%s: pregled %+v, obrisano %+v", kanal, pregled, b)
	}
	return b
}

// Dokumenti kanala brišu se sa spremišta nakon knjige: odlaze oni s drugih
// čvorova, a ostaju oni nastali ovdje. Kad spremište ne radi, brisanje javi
// grešku i što je iz baze već obrisano.
func TestBrisanjeKanalaISadrzaja(t *testing.T) {
	s := rubniCvor(t, "laptop-baranja")
	probnoBrisanje(t, s)
	sp, err := sadrzaj.Otvori("")
	if err != nil {
		t.Fatal(err)
	}
	s.SetSpremiste(sp)
	kanal := "prijave/16/2026"
	tudji := []byte("%PDF-1.4 prijava Pere Perića")
	otisak, err := sp.Upisi(ctxRub, "application/pdf", tudji, "cvor:ured", sadrzaj.Veza{Entitet: "prijave", EntitetID: "p-16", Uloga: "izvornik", Kanal: kanal})
	if err != nil {
		t.Fatal(err)
	}
	nas, err := sp.Upisi(ctxRub, "image/jpeg", []byte("fotografija Ive Ivića"), "", sadrzaj.Veza{Entitet: "prijave", EntitetID: "p-ivo", Uloga: "slika:1", Kanal: kanal})
	if err != nil {
		t.Fatal(err)
	}
	drugi, _ := sp.Upisi(ctxRub, "application/pdf", []byte("%PDF-1.4 prijava BP 3"), "cvor:ured", sadrzaj.Veza{Entitet: "prijave", EntitetID: "p-3", Uloga: "izvornik", Kanal: "prijave/3/2026"})
	for _, k := range []string{kanal, "prijave/17/2026"} {
		tudjaVerzija(t, s, k, "probni", "r-"+k)
	}
	want := Brisanje{Kanal: kanal, Verzija: 1, Dokumenata: 1, Bajtova: int64(len(tudji)), OstajeDokumenata: 1}
	if b := obrisiKanal(t, s, kanal); b != want {
		t.Fatalf("brisanje: %+v", b)
	}
	if sp.Ima(ctxRub, otisak) || !sp.Ima(ctxRub, nas) || !sp.Ima(ctxRub, drugi) {
		t.Errorf("sadržaj nakon brisanja kanala: s ureda %v, naš %v, BP 3 %v", sp.Ima(ctxRub, otisak), sp.Ima(ctxRub, nas), sp.Ima(ctxRub, drugi))
	}

	if err := sp.Zatvori(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.PregledBrisanja(ctxRub, "prijave/17/2026"); err == nil {
		t.Error("pregled uz zatvoreno spremište")
	}
	b, err := s.PurgeChannel(ctxRub, "prijave/17/2026")
	if err == nil || b.Verzija != 1 || !strings.HasPrefix(err.Error(), "Obrisani su zapisi koji su stigli s drugih računala, ali njihovi dokumenti nisu.") {
		t.Errorf("zatvoreno spremište: %+v %v", b, err)
	}
	if _, err := s.Channels(ctxRub); err == nil {
		t.Error("popis kanala uz zatvoreno spremište")
	}
	if c, _ := s.rec.CountByChannel(ctxRub); c["prijave/17/2026"] != 0 {
		t.Errorf("knjiga kanala nije obrisana: %v", c)
	}
}

// Popis kanala kaže koje pretplata pokriva. Kanal pod pretplatom ne briše
// se, ostali da. Kad se pretplate ili knjiga ne mogu pročitati, ne briše se
// ništa.
func TestBrisanjeNezeljenihKanala(t *testing.T) {
	s := rubniCvor(t, "laptop-baranja")
	probnoBrisanje(t, s)
	for _, k := range []string{"ocitanja/16/2026", "ocitanja/3/2026", "ocitanja/16/2025"} {
		tudjaVerzija(t, s, k, "probni", "r-"+k)
	}
	if _, err := pretplateNa(s).AddSubscription(ctxRub, pretplate.Subscription{Kind: "ocitanja", AreaID: 16, YearFrom: 2026}); err != nil {
		t.Fatal(err)
	}
	za, err := s.ChannelsFor(ctxRub, "ocitanja", 16, 0)
	if err != nil || strings.Join(za, ",") != "ocitanja/16/2026,ocitanja/16/2025" {
		t.Errorf("kanali BP 16: %v %v", za, err)
	}
	if za, _ := s.ChannelsFor(ctxRub, "", 0, 2025); strings.Join(za, ",") != "ocitanja/16/2025" {
		t.Errorf("kanali 2025.: %v", za)
	}
	if za, _ := s.ChannelsFor(ctxRub, "dnevnici", 0, 0); len(za) != 0 {
		t.Errorf("kanali dnevnika: %v", za)
	}

	popis, err := s.Channels(ctxRub)
	if err != nil {
		t.Fatal(err)
	}
	obrisano := map[string]int{}
	for _, c := range popis {
		if c.Wanted {
			if _, err := s.PurgeChannel(ctxRub, c.Channel); err == nil || !strings.HasPrefix(err.Error(), "Ništa nije obrisano") {
				t.Errorf("kanal pod pretplatom %s: %v", c.Channel, err)
			}
			continue
		}
		obrisano[c.Channel] = obrisiKanal(t, s, c.Channel).Verzija
	}
	if len(obrisano) != 2 || obrisano["ocitanja/3/2026"] != 1 || obrisano["ocitanja/16/2025"] != 1 {
		t.Errorf("obrisano %v", obrisano)
	}
	if c, _ := s.rec.CountByChannel(ctxRub); c["ocitanja/16/2026"] != 1 || len(c) != 1 {
		t.Errorf("ostalo u knjizi: %v", c)
	}

	bezKnjige := rubniCvor(t, "laptop-drugi")
	probnoBrisanje(t, bezKnjige)
	pokvariTablicu(t, bezKnjige, "record_versions")
	if _, err := bezKnjige.PregledBrisanja(ctxRub, "prijave/5/2026"); err == nil {
		t.Error("pregled brisanja bez čitljive knjige")
	}

	pokvariTablicu(t, s, "subscriptions")
	if _, err := s.Channels(ctxRub); err == nil {
		t.Error("popis kanala bez čitljivih pretplata")
	}
	if _, err := s.ChannelsFor(ctxRub, "", 0, 0); err == nil {
		t.Error("kanali za izvoz bez čitljivih pretplata")
	}
	if _, err := s.PurgeChannel(ctxRub, "ocitanja/3/2026"); err == nil {
		t.Error("brisanje kanala bez čitljivih pretplata")
	}
}

// Dokument treba zapisu koji ostaje kad ga spominje vlastita verzija, a
// zapis nakon brisanja ostaje: zadnja vlastita verzija je živa, a zadnja
// verzija nije tuđe brisanje.
func TestDokumentTrebaZapisuKojiOstaje(t *testing.T) {
	s := rubniCvor(t, "laptop-baranja")
	kanal := "prijave/16/2026"
	ured := ledger.New(s.db, "cop-osijek-ured")
	upis := func(rec *ledger.Recorder, id string, obrisano bool, otisak string) {
		t.Helper()
		zapis := map[string]string{"id": id, "otisak": otisak}
		var err error
		if obrisano {
			_, err = rec.ArchiveIn(ctxRub, s.db, kanal, "prijave", id, zapis)
		} else {
			_, err = rec.RecordIn(ctxRub, s.db, kanal, "prijave", id, zapis)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	upis(s.rec, "p-ziva", false, "fotografija-1")
	upis(s.rec, "p-ured-obrisao", false, "fotografija-1")
	upis(ured, "p-ured-obrisao", true, "fotografija-1")
	upis(s.rec, "p-obrisana-ovdje", false, "fotografija-1")
	upis(s.rec, "p-obrisana-ovdje", true, "")
	upis(ured, "p-ureda", false, "fotografija-1")
	upis(s.rec, "p-ured-ispravio", false, "fotografija-1")
	upis(ured, "p-ured-ispravio", false, "fotografija-2")
	upis(s.rec, "p-obrisan-pa-ured", false, "fotografija-1")
	upis(ured, "p-obrisan-pa-ured", true, "fotografija-1")
	upis(ured, "p-obrisan-pa-ured", false, "fotografija-2")
	upis(s.rec, "p-obrisan-pa-nas", false, "fotografija-1")
	upis(ured, "p-obrisan-pa-nas", true, "fotografija-1")
	upis(s.rec, "p-obrisan-pa-nas", false, "fotografija-2")
	for _, c := range []struct {
		id, otisak string
		treba      bool
	}{
		{"p-ziva", "fotografija-1", true},
		{"p-ziva", "fotografija-2", false},
		{"p-ured-obrisao", "fotografija-1", false},
		{"p-obrisana-ovdje", "fotografija-1", false},
		{"p-ureda", "fotografija-1", false},
		{"p-ured-ispravio", "fotografija-1", true},
		{"p-ured-ispravio", "fotografija-2", false},
		{"p-obrisan-pa-ured", "fotografija-1", false},
		{"p-obrisan-pa-nas", "fotografija-2", true},
		{"p-nema", "fotografija-1", false},
	} {
		if treba, err := s.trebaZapisuKojiOstaje(ctxRub, c.otisak, "prijave", c.id); err != nil || treba != c.treba {
			t.Errorf("%s, %s: treba %v, %v", c.id, c.otisak, treba, err)
		}
	}
	pokvariTablicu(t, s, "record_versions")
	if _, err := s.trebaZapisuKojiOstaje(ctxRub, "fotografija-1", "prijave", "p-ziva"); err == nil {
		t.Error("provjera bez čitljive knjige")
	}
}

// Pregled i brisanje moraju se slagati i kad obrisani vlastiti zapis (koji je
// ured potom ponovno napisao) nosi dokument s ureda, a upiti nad record_versions
// ne smiju skenirati cijelu tablicu ni kad knjiga ima 50.000 redaka.
func TestBrisanjeKanalaDokumentObrisanoPaPonovnoIPlan(t *testing.T) {
	s := rubniCvor(t, "laptop-baranja")
	probnoBrisanje(t, s)
	sp, err := sadrzaj.Otvori("")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := sp.Zatvori(); err != nil {
			t.Error(err)
		}
	})
	s.SetSpremiste(sp)

	kanal := "prijave/16/2026"
	ured := ledger.New(s.db, "cop-osijek-ured")
	foto := []byte("JPEG-obrisane-prijave")
	otisak, err := sp.Upisi(ctxRub, "image/jpeg", foto, "cvor:ured", sadrzaj.Veza{
		Entitet: "prijave", EntitetID: "p-obrisana-pa-nova", Uloga: "slika:1", Kanal: kanal,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.rec.RecordIn(ctxRub, s.db, kanal, "prijave", "p-obrisana-pa-nova", map[string]string{"id": "p-obrisana-pa-nova", "otisak": otisak}); err != nil {
		t.Fatal(err)
	}
	if _, err := ured.ArchiveIn(ctxRub, s.db, kanal, "prijave", "p-obrisana-pa-nova", map[string]string{"id": "p-obrisana-pa-nova", "otisak": otisak}); err != nil {
		t.Fatal(err)
	}
	if _, err := ured.RecordIn(ctxRub, s.db, kanal, "prijave", "p-obrisana-pa-nova", map[string]string{"id": "p-obrisana-pa-nova", "otisak": "druga"}); err != nil {
		t.Fatal(err)
	}

	b := obrisiKanal(t, s, kanal)
	if b.Dokumenata != 1 || b.OstajeDokumenata != 0 || sp.Ima(ctxRub, otisak) {
		t.Errorf("brisanje dokumenta obrisanog pa ponovno pisanog zapisa: %+v, ostao=%v", b, sp.Ima(ctxRub, otisak))
	}

	// Plan upita na knjizi s 50.000 redaka
	tx, err := s.db.BeginTx(ctxRub, nil)
	if err != nil {
		t.Fatal(err)
	}
	stmt, err := tx.PrepareContext(ctxRub, `INSERT INTO record_versions
		(version_id, entity, entity_id, node_id, supersedes, archived, payload, created_at, schema_version, channel)
		VALUES (?, 'readings', ?, 'cop-osijek-ured', '', 0, '{}', '2026-05-01T00:00:00Z', 1, ?)`)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 50000; i++ {
		ch := "ocitanja/16/2026"
		if i%5 == 0 {
			ch = "ocitanja/3/2026"
		}
		if _, err := stmt.ExecContext(ctxRub, fmt.Sprintf("01960000-%04x-7000-8000-%012x", i>>16, i), fmt.Sprintf("r-%d", i), ch); err != nil {
			t.Fatal(err)
		}
	}
	if err := stmt.Close(); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.ExecContext(ctxRub, `ANALYZE`); err != nil {
		t.Fatal(err)
	}

	oblik, najvisa := ledger.OznakeGranice(ledger.Sada())
	for _, p := range []struct {
		naziv string
		upit  string
		args  []any
	}{
		{"tudjiSpomeniciVlastitih", tudjiSpomeniciVlastitih, []any{
			sql.Named("kanal", kanal), sql.Named("cvor", s.rec.Cvor()),
			sql.Named("oblik", oblik), sql.Named("najvisa", najvisa),
		}},
		{"dokumentZapisaKojiOstaje", dokumentZapisaKojiOstaje, []any{
			sql.Named("otisak", otisak), sql.Named("entitet", "prijave"), sql.Named("id", "p-obrisana-pa-nova"),
			sql.Named("cvor", s.rec.Cvor()), sql.Named("oblik", oblik), sql.Named("najvisa", najvisa),
		}},
	} {
		rows, err := s.db.QueryContext(ctxRub, "EXPLAIN QUERY PLAN "+p.upit, p.args...)
		if err != nil {
			t.Fatalf("EXPLAIN %s: %v", p.naziv, err)
		}
		var plan []string
		for rows.Next() {
			var id, parent, notused int
			var detail string
			if err := rows.Scan(&id, &parent, &notused, &detail); err != nil {
				t.Fatal(err)
			}
			plan = append(plan, detail)
		}
		_ = rows.Close()
		tekst := strings.Join(plan, "\n")
		if strings.Contains(tekst, "SCAN record_versions") {
			t.Errorf("%s radi puni SCAN record_versions:\n%s", p.naziv, tekst)
		}
		t.Logf("%s plan:\n%s", p.naziv, tekst)
	}
	start := time.Now()
	tx2, err := s.db.BeginTx(ctxRub, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx2.Rollback()
	if _, err := citajZapise(ctxRub, tx2, tudjiSpomeniciVlastitih, []any{
		sql.Named("kanal", "ocitanja/16/2026"), sql.Named("cvor", s.rec.Cvor()),
		sql.Named("oblik", oblik), sql.Named("najvisa", najvisa),
	}, true); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(start); d > time.Second {
		t.Errorf("tudjiSpomeniciVlastitih na 50.000 redaka trajao %v", d)
	}
}
