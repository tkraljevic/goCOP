package peers_test

// Brisanje kanala s goCOP-ovim tablicama površine (očitanja, dnevnici,
// vodočuvarski listovi, prijave) na jednom čvoru, bez mreže: što odlazi s
// površine, iz knjige i iz spremišta, što ostaje jer je nastalo ovdje, i da
// pregled prije brisanja kaže isto što brisanje učini. Zapisi koji su
// „stigli s ureda” upisani su drugim autorom u istu bazu, kao da ih je
// razmjena donijela. Testovi su ovdje, a ne u paketu peers, jer znaju
// goCOP-ove tablice; koraci brisanja u N05 sele u goCOP-ov paket, a opći
// testovi brisanja ostaju u peers.

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gocop/internal/brisanjekanala"
	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/peers"
	"gocop/internal/sadrzaj"
)

// rubniCvorSBazom je čvor bez mreže i portova, s bazom i knjigom za upise
// u testu i s goCOP-ovim koracima brisanja kanala
func rubniCvorSBazom(t *testing.T, id string) *node {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "gocop.db")
	baza, err := db.BazaIzPredloska(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { baza.Close() })
	cvor, err := peers.LoadNode(dbPath, id, id, "test")
	if err != nil {
		t.Fatal(err)
	}
	rec := ledger.New(baza, id)
	svc, err := peers.NewService(baza, rec, cvor, peers.Ports{})
	if err != nil {
		t.Fatal(err)
	}
	if err := brisanjekanala.Prijavi(svc); err != nil {
		t.Fatal(err)
	}
	return &node{id: id, db: baza, svc: svc, rec: rec}
}

// tudjaVerzija upisuje verziju zapisa kakvu je ovaj čvor primio s ureda
func tudjaVerzija(t *testing.T, n *node, kanal, entitet, id string) {
	t.Helper()
	if _, err := ledger.New(n.db, "cop-osijek-ured").RecordIn(ctxRub, n.db, kanal, entitet, id, map[string]string{"id": id}); err != nil {
		t.Fatal(err)
	}
}

// vlastitaVerzija upisuje verziju zapisa koju je napisao ovaj čvor
func vlastitaVerzija(t *testing.T, n *node, kanal, entitet, id string) {
	t.Helper()
	if _, err := n.rec.RecordIn(ctxRub, n.db, kanal, entitet, id, map[string]string{"id": id}); err != nil {
		t.Fatal(err)
	}
}

// vodocuvarskiList upisuje dnevni list vodočuvara mimo knjige, s izvornikom
// i zadatkom
func vodocuvarskiList(t *testing.T, n *node, id string, area int, datum string) {
	t.Helper()
	sada := time.Now().UTC()
	if _, err := n.db.Exec(`INSERT INTO vodocuvarski_listovi (id, user_id, area_id, datum, created_at, updated_at) VALUES (?, 'u-1', ?, ?, ?, ?)`,
		id, area, datum, sada, sada); err != nil {
		t.Fatal(err)
	}
	if _, err := n.db.Exec(`INSERT INTO vodocuvarski_izvornici (list_id, otisak, updated_at) VALUES (?, ?, ?)`, id, "otisak-"+id, sada); err != nil {
		t.Fatal(err)
	}
	if _, err := n.db.Exec(`INSERT INTO vodocuvarski_zadaci (id, user_id, area_id, tekst, zadano_at, list_id, updated_at) VALUES (?, 'u-1', ?, 'obići nasip', ?, ?, ?)`,
		"z-"+id, area, sada, id, sada); err != nil {
		t.Fatal(err)
	}
}

// prijavaSIzvornikom upisuje prijavu s izvornikom mimo knjige
func prijavaSIzvornikom(t *testing.T, n *node, id string, area int, datum string) {
	t.Helper()
	sada := time.Now().UTC()
	if _, err := n.db.Exec(`INSERT INTO prijave (id, user_id, area_id, datum, created_at, updated_at) VALUES (?, 'u-1', ?, ?, ?, ?)`, id, area, datum, sada, sada); err != nil {
		t.Fatal(err)
	}
	if _, err := n.db.Exec(`INSERT INTO prijave_izvornici (prijava_id, otisak, updated_at) VALUES (?, ?, ?)`, id, "otisak-"+id, sada); err != nil {
		t.Fatal(err)
	}
}

// dnevnikSListomIUpisom upisuje dnevnik kanala s jednim listom i upisom
func dnevnikSListomIUpisom(t *testing.T, n *node, id, kanal string) {
	t.Helper()
	sada := time.Now().UTC()
	if _, err := n.db.Exec(`INSERT INTO journals (id, kind, channel, created_at, updated_at) VALUES (?, 'A.01', ?, ?, ?)`, id, kanal, sada, sada); err != nil {
		t.Fatal(err)
	}
	if _, err := n.db.Exec(`INSERT INTO journal_entries (id, journal_id, date, kind, created_at, updated_at) VALUES (?, ?, '2026-03-02', 'rad', ?, ?)`, "e-"+id, id, sada, sada); err != nil {
		t.Fatal(err)
	}
	if _, err := n.db.Exec(`INSERT INTO journal_sheets (id, journal_id, date, created_at, updated_at) VALUES (?, ?, '2026-03-02', ?, ?)`, "l-"+id, id, sada, sada); err != nil {
		t.Fatal(err)
	}
}

func prebroji(t *testing.T, n *node, upit string, args ...any) int {
	t.Helper()
	var broj int
	if err := n.db.QueryRow(upit, args...).Scan(&broj); err != nil {
		t.Fatal(err)
	}
	return broj
}

// Brisanje kanala dnevnika, vodočuvarskih listova i prijava koji su stigli
// s ureda miče s površine samo zapise tog područja i godine (s upisima,
// izvornicima i zadacima), a iz knjige verzije kanala. Ostala područja i
// godine ostaju.
func TestBrisanjeKanalaSvakeVrste(t *testing.T) {
	n := rubniCvorSBazom(t, "laptop-baranja")

	// dnevnik BP 16 s upisom i listom, i dnevnik BP 3 koji ostaje
	for _, d := range []struct{ id, kanal string }{{"d-16", "dnevnici/16/2026"}, {"d-3", "dnevnici/3/2026"}} {
		dnevnikSListomIUpisom(t, n, d.id, d.kanal)
		tudjaVerzija(t, n, d.kanal, "journals", d.id)
	}
	if b := obrisiKanal(t, n, "dnevnici/16/2026"); b != (peers.Brisanje{Kanal: "dnevnici/16/2026", Zapisa: 3, Verzija: 1}) {
		t.Errorf("brisanje dnevnika: %+v", b)
	}
	if prebroji(t, n, `SELECT count(*) FROM journals`) != 1 || prebroji(t, n, `SELECT count(*) FROM journal_entries WHERE journal_id = 'd-16'`) != 0 ||
		prebroji(t, n, `SELECT count(*) FROM journal_sheets WHERE journal_id = 'd-16'`) != 0 || prebroji(t, n, `SELECT count(*) FROM journal_entries`) != 1 {
		t.Error("dnevnik BP 16 nije obrisan cijeli ili je obrisan i BP 3")
	}

	// vodočuvarski listovi: ista godina drugog područja i druga godina ostaju
	vodocuvarskiList(t, n, "v-16", 16, "2026-05-04")
	vodocuvarskiList(t, n, "v-16-lani", 16, "2025-05-04")
	vodocuvarskiList(t, n, "v-3", 3, "2026-05-04")
	tudjaVerzija(t, n, "vodocuvarski/16/2026", "vodocuvarski_listovi", "v-16")
	tudjaVerzija(t, n, "vodocuvarski/16/2026", "vodocuvarski_zadaci", "z-v-16")
	tudjaVerzija(t, n, "vodocuvarski/16/2025", "vodocuvarski_zadaci", "z-v-16-lani")
	if b := obrisiKanal(t, n, "vodocuvarski/16/2026"); b.Zapisa != 3 || b.Verzija != 2 || b.OstajeZapisa != 0 {
		t.Errorf("brisanje vodočuvarskih listova: %+v", b)
	}
	if prebroji(t, n, `SELECT count(*) FROM vodocuvarski_listovi WHERE id = 'v-16'`) != 0 ||
		prebroji(t, n, `SELECT count(*) FROM vodocuvarski_izvornici WHERE list_id = 'v-16'`) != 0 ||
		prebroji(t, n, `SELECT count(*) FROM vodocuvarski_zadaci WHERE list_id = 'v-16'`) != 0 {
		t.Error("list BP 16 iz 2026. je ostao")
	}
	if prebroji(t, n, `SELECT count(*) FROM vodocuvarski_listovi`) != 2 || prebroji(t, n, `SELECT count(*) FROM vodocuvarski_zadaci`) != 2 {
		t.Error("obrisani su i listovi drugog područja ili godine")
	}

	// prijave
	prijavaSIzvornikom(t, n, "p-16", 16, "2026-07-01")
	prijavaSIzvornikom(t, n, "p-3", 3, "2026-07-01")
	tudjaVerzija(t, n, "prijave/16/2026", "prijave", "p-16")
	if b := obrisiKanal(t, n, "prijave/16/2026"); b.Zapisa != 2 || b.Verzija != 1 {
		t.Errorf("brisanje prijava: %+v", b)
	}
	if prebroji(t, n, `SELECT count(*) FROM prijave`) != 1 || prebroji(t, n, `SELECT count(*) FROM prijave_izvornici`) != 1 ||
		prebroji(t, n, `SELECT count(*) FROM prijave WHERE id = 'p-3'`) != 1 {
		t.Error("prijave: obrisano krivo područje ili ništa")
	}
	if c := knjiga(t, n); c["dnevnici/16/2026"]+c["vodocuvarski/16/2026"]+c["prijave/16/2026"] != 0 || c["dnevnici/3/2026"] != 1 {
		t.Errorf("knjiga nakon brisanja: %v", c)
	}

	// kanal nepoznate vrste se ne briše
	tudjaVerzija(t, n, "vodostaji/16/2026", "probni", "x")
	if _, err := n.svc.PurgeChannel(ctxRub, "vodostaji/16/2026"); err == nil || !strings.Contains(err.Error(), "ti se podaci s ovog računala ne brišu") {
		t.Errorf("nepoznata vrsta: %v", err)
	}
	if c := knjiga(t, n); c["vodostaji/16/2026"] != 1 {
		t.Error("knjiga kanala nepoznate vrste je obrisana")
	}
}

// Odluke (13. 10. 2026.): brisanje kanala ne dira ono što je nastalo na
// ovom računalu. U svakoj vrsti jedan zapis je napisan ovdje, a drugi je
// stigao s ureda: prvi ostaje s površine i iz knjige, drugi odlazi.
// Dnevnik s ureda u koji je ovdje upisan rad ostaje, jer bez njega upis
// nema gdje stajati; njegov list s ureda odlazi.
func TestBrisanjeKanalaOstavljaNastaloOvdje(t *testing.T) {
	n := rubniCvorSBazom(t, "laptop-baranja")
	oc := "ocitanja/16/2026"
	if _, err := n.db.Exec(`INSERT INTO readings (id, station_id, measured_at, level_cm, created_at, updated_at, channel)
		VALUES ('r-nase', 'st-1', '2026-03-01 07:00:00', 210, '2026-03-01', '2026-03-01', ?), ('r-ured', 'st-1', '2026-03-02 07:00:00', 215, '2026-03-02', '2026-03-02', ?)`, oc, oc); err != nil {
		t.Fatal(err)
	}
	vlastitaVerzija(t, n, oc, "readings", "r-nase")
	tudjaVerzija(t, n, oc, "readings", "r-nase") // ured je naše očitanje ispravio
	tudjaVerzija(t, n, oc, "readings", "r-ured")
	if b := obrisiKanal(t, n, oc); b != (peers.Brisanje{Kanal: oc, Zapisa: 1, Verzija: 2, OstajeZapisa: 1, OstajeVerzija: 1}) {
		t.Errorf("očitanja: %+v", b)
	}
	if prebroji(t, n, `SELECT count(*) FROM readings WHERE id = 'r-nase'`) != 1 || prebroji(t, n, `SELECT count(*) FROM readings WHERE id = 'r-ured'`) != 0 {
		t.Error("očitanja: obrisano krivo")
	}

	vk := "vodocuvarski/16/2026"
	vodocuvarskiList(t, n, "v-ivo", 16, "2026-05-04")
	vodocuvarskiList(t, n, "v-pero", 16, "2026-05-04")
	vlastitaVerzija(t, n, vk, "vodocuvarski_listovi", "v-ivo")
	vlastitaVerzija(t, n, vk, "vodocuvarski_zadaci", "z-v-ivo")
	tudjaVerzija(t, n, vk, "vodocuvarski_izvornici", "v-ivo") // ured je ovjerio Ivin list
	tudjaVerzija(t, n, vk, "vodocuvarski_listovi", "v-pero")
	tudjaVerzija(t, n, vk, "vodocuvarski_zadaci", "z-v-pero")
	if b := obrisiKanal(t, n, vk); b != (peers.Brisanje{Kanal: vk, Zapisa: 4, Verzija: 3, OstajeZapisa: 2, OstajeVerzija: 2}) {
		t.Errorf("vodočuvarski dnevnik: %+v", b)
	}
	if prebroji(t, n, `SELECT count(*) FROM vodocuvarski_listovi WHERE id = 'v-ivo'`) != 1 || prebroji(t, n, `SELECT count(*) FROM vodocuvarski_zadaci WHERE id = 'z-v-ivo'`) != 1 ||
		prebroji(t, n, `SELECT count(*) FROM vodocuvarski_listovi WHERE id = 'v-pero'`) != 0 || prebroji(t, n, `SELECT count(*) FROM vodocuvarski_izvornici`) != 0 {
		t.Error("vodočuvarski dnevnik: obrisano krivo")
	}

	pk := "prijave/16/2026"
	prijavaSIzvornikom(t, n, "p-nasa", 16, "2026-07-01")
	prijavaSIzvornikom(t, n, "p-ured", 16, "2026-07-02")
	vlastitaVerzija(t, n, pk, "prijave", "p-nasa")
	vlastitaVerzija(t, n, pk, "prijave_izvornici", "p-nasa")
	tudjaVerzija(t, n, pk, "prijave", "p-ured")
	if b := obrisiKanal(t, n, pk); b != (peers.Brisanje{Kanal: pk, Zapisa: 2, Verzija: 1, OstajeZapisa: 2, OstajeVerzija: 2}) {
		t.Errorf("prijave: %+v", b)
	}

	dk := "dnevnici/16/2026"
	dnevnikSListomIUpisom(t, n, "d-ured", dk)
	tudjaVerzija(t, n, dk, "journals", "d-ured")
	tudjaVerzija(t, n, dk, "journal_sheets", "l-d-ured")
	vlastitaVerzija(t, n, dk, "journal_entries", "e-d-ured")
	if b := obrisiKanal(t, n, dk); b != (peers.Brisanje{Kanal: dk, Zapisa: 1, Verzija: 2, OstajeZapisa: 2, OstajeVerzija: 1}) {
		t.Errorf("dnevnici: %+v", b)
	}
	if prebroji(t, n, `SELECT count(*) FROM journals`) != 1 || prebroji(t, n, `SELECT count(*) FROM journal_entries`) != 1 || prebroji(t, n, `SELECT count(*) FROM journal_sheets`) != 0 {
		t.Error("dnevnici: obrisano krivo")
	}

	// drugo brisanje istog kanala nema više što obrisati
	if b := obrisiKanal(t, n, pk); b != (peers.Brisanje{Kanal: pk, OstajeZapisa: 2, OstajeVerzija: 2}) {
		t.Errorf("drugo brisanje: %+v", b)
	}
}

// Kad brisanje s površine ili iz knjige padne, ništa se ne briše: ni
// površina ni knjiga kanala. Svaki kvar pogađa samo svoj kanal.
func TestBrisanjeKanalaKadUpisPadne(t *testing.T) {
	n := rubniCvorSBazom(t, "laptop-baranja")
	sada := time.Now().UTC()
	if _, err := n.db.Exec(`INSERT INTO journals (id, kind, channel, created_at, updated_at) VALUES ('d-16', 'A.01', 'dnevnici/16/2026', ?, ?)`, sada, sada); err != nil {
		t.Fatal(err)
	}
	if _, err := n.db.Exec(`INSERT INTO journal_entries (id, journal_id, date, kind, created_at, updated_at) VALUES ('e-1', 'd-16', '2026-03-02', 'rad', ?, ?)`, sada, sada); err != nil {
		t.Fatal(err)
	}
	vodocuvarskiList(t, n, "v-17", 17, "2026-05-04")
	prijavaSIzvornikom(t, n, "p-18", 18, "2026-07-01")
	prijavaSIzvornikom(t, n, "p-19", 19, "2026-07-01")
	for _, p := range []struct {
		kanal, povrsina string
		kvar            [3]string
	}{
		{"dnevnici/16/2026", `SELECT count(*) FROM journals WHERE id = 'd-16'`, [3]string{"DELETE", "journal_entries", "OLD.journal_id = 'd-16'"}},
		{"vodocuvarski/17/2026", `SELECT count(*) FROM vodocuvarski_listovi WHERE id = 'v-17'`, [3]string{"DELETE", "vodocuvarski_izvornici", "OLD.list_id = 'v-17'"}},
		{"prijave/18/2026", `SELECT count(*) FROM prijave WHERE id = 'p-18'`, [3]string{"DELETE", "prijave_izvornici", "OLD.prijava_id = 'p-18'"}},
		{"prijave/19/2026", `SELECT count(*) FROM prijave WHERE id = 'p-19'`, [3]string{"DELETE", "record_versions", "OLD.channel = 'prijave/19/2026'"}},
	} {
		tudjaVerzija(t, n, p.kanal, "probni", "r-"+p.kanal)
		peers.KvarUpisa(t, n.svc, p.kvar[0], p.kvar[1], p.kvar[2])
		if b, err := n.svc.PurgeChannel(ctxRub, p.kanal); err == nil || b != (peers.Brisanje{Kanal: p.kanal}) {
			t.Errorf("%s: brisanje je prošlo iako upis u %s nije: %+v", p.kanal, p.kvar[1], b)
		}
		if prebroji(t, n, p.povrsina) != 1 {
			t.Errorf("%s: površina je obrisana", p.kanal)
		}
		if c := knjiga(t, n); c[p.kanal] != 1 {
			t.Errorf("%s: knjiga kanala %v", p.kanal, c)
		}
	}
}

// Kanal u kojem su ostali samo dokumenti s drugih računala, bez ijedne
// verzije u knjizi, stoji u tablici „Što računalo drži”, pa se brisanje
// dokumenata može ponoviti. Nakon brisanja ga više nema.
func TestKanalSamoSDokumentimaSeDaObrisati(t *testing.T) {
	n := rubniCvorSBazom(t, "laptop-baranja")
	sp, err := sadrzaj.Otvori("")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := sp.Zatvori(); err != nil {
			t.Error(err)
		}
	})
	n.svc.SetSpremiste(sp)
	kanal := "prijave/16/2026"
	tudji := []byte("%PDF-1.4 prijava Pere Perića")
	otisak, err := sp.Upisi(ctxRub, "application/pdf", tudji, "cvor:ured", sadrzaj.Veza{Entitet: "prijave", EntitetID: "p-16", Uloga: "izvornik", Kanal: kanal})
	if err != nil {
		t.Fatal(err)
	}
	tudjaVerzija(t, n, "prijave/3/2026", "prijave", "p-3")

	popis, err := n.svc.Channels(ctxRub)
	if err != nil || len(popis) != 2 || popis[0].Channel != "prijave/3/2026" || popis[1].Channel != kanal || popis[1].Versions != 0 || popis[1].Wanted {
		t.Fatalf("kanali %+v, %v", popis, err)
	}
	if b := obrisiKanal(t, n, kanal); b != (peers.Brisanje{Kanal: kanal, Dokumenata: 1, Bajtova: int64(len(tudji))}) {
		t.Errorf("brisanje: %+v", b)
	}
	if sp.Ima(ctxRub, otisak) {
		t.Error("dokument je ostao")
	}
	if popis, err := n.svc.Channels(ctxRub); err != nil || len(popis) != 1 {
		t.Errorf("kanali nakon brisanja %+v, %v", popis, err)
	}
}

// Paket arhive vodostaja stigao je s ureda dok je laptop pratio sve vrste
// za BP 16, a pravilo je poslije maknuto. Paket se s računala ne briše, pa
// kanal arhiva/16/0 nije na popisu kanala ni kad ga pretplata ne pokriva;
// kanal prijava u kojem su ostali samo dokumenti s ureda jest. S paketom na
// popisu stranica pretplata nije mogla složiti tablicu „Što računalo drži”.
func TestPaketArhiveNijeNaPopisuKanala(t *testing.T) {
	n := rubniCvorSBazom(t, "laptop-baranja")
	sp, err := sadrzaj.Otvori("")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := sp.Zatvori(); err != nil {
			t.Error(err)
		}
	})
	n.svc.SetSpremiste(sp)
	for _, u := range []struct{ vrsta, podaci, kanal string }{
		{"application/vnd.gocop.arhiva", "izmišljeni paket letve Primjerovo, cijela povijest", "arhiva/16/0"},
		{"application/pdf", "%PDF-1.4 prijava Pere Perića", "prijave/16/2026"},
	} {
		if _, err := sp.Upisi(ctxRub, u.vrsta, []byte(u.podaci), "cvor:cop-osijek-ured", sadrzaj.Veza{Entitet: "probni", EntitetID: u.kanal, Uloga: "paket", Kanal: u.kanal}); err != nil {
			t.Fatal(err)
		}
	}

	popis, err := n.svc.Channels(ctxRub)
	if err != nil || len(popis) != 1 || popis[0].Channel != "prijave/16/2026" || popis[0].Wanted {
		t.Fatalf("kanali %+v, %v", popis, err)
	}
	if _, err := n.svc.PregledBrisanja(ctxRub, popis[0].Channel); err != nil {
		t.Errorf("pregled brisanja kanala prijava: %v", err)
	}
	if za, err := n.svc.ChannelsFor(ctxRub, "", 16, 0); err != nil || strings.Join(za, ",") != "prijave/16/2026" {
		t.Errorf("kanali BP 16 za izvoz: %v %v", za, err)
	}
}

// knjiga je broj verzija po kanalu u knjizi čvora
func knjiga(t *testing.T, n *node) map[string]int {
	t.Helper()
	c, err := n.rec.CountByChannel(ctxRub)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// obrisiKanal briše kanal i provjerava da je pregled prije brisanja rekao
// isto
func obrisiKanal(t *testing.T, n *node, kanal string) peers.Brisanje {
	t.Helper()
	pregled, err := n.svc.PregledBrisanja(ctxRub, kanal)
	if err != nil {
		t.Fatalf("pregled %s: %v", kanal, err)
	}
	b, err := n.svc.PurgeChannel(ctxRub, kanal)
	if err != nil {
		t.Fatalf("brisanje %s: %v", kanal, err)
	}
	if b != pregled {
		t.Errorf("%s: pregled %+v, obrisano %+v", kanal, pregled, b)
	}
	return b
}
