package peers

// Sadržaj na jednom čvoru, bez mreže: otpuštanje primljenog sadržaja kad mu
// istekne rok, što se šalje drugom čvoru na njegove želje, što se od
// primljenog upiše i opis za dnevnik razmjene.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"gocop/internal/pretplate"
	"gocop/internal/sadrzaj"

	_ "modernc.org/sqlite"
)

// spremisteNaDisku otvara spremište u datoteci i vezu na istu datoteku,
// kojom test pomiče vrijeme primitka
func spremisteNaDisku(t *testing.T) (*sadrzaj.Spremiste, *sql.DB) {
	t.Helper()
	put := filepath.Join(t.TempDir(), "sadrzaj.db")
	sp, err := sadrzaj.Otvori(put)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sp.Zatvori() })
	veza, err := sql.Open("sqlite", put+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { veza.Close() })
	return sp, veza
}

// primljenPrije upiše sadržaj kao da je stigao s drugog čvora prije zadanog
// broja dana
func primljenPrije(t *testing.T, sp *sadrzaj.Spremiste, veza *sql.DB, izvor, kanal, tekst string, dana int) string {
	t.Helper()
	b := []byte("%PDF-1.4 " + tekst)
	o, err := sp.Upisi(ctxRub, "application/pdf", b, izvor, sadrzaj.Veza{Entitet: "prijave", EntitetID: tekst, Uloga: "izvornik", Kanal: kanal})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := veza.Exec(`UPDATE sadrzaj SET primljeno = ? WHERE otisak = ?`, time.Now().UTC().AddDate(0, 0, -dana), o); err != nil {
		t.Fatal(err)
	}
	return o
}

// Primljeni sadržaj kojem je po pretplati istekao rok miče se s računala;
// sadržaj u roku, sadržaj kanala bez roka i vlastiti sadržaj ostaju.
func TestOtpustanjeStarogSadrzaja(t *testing.T) {
	s := rubniCvor(t, "laptop-baranja")
	if n, b, err := s.OtpustiStare(ctxRub); n != 0 || b != 0 || err != nil {
		t.Errorf("bez spremišta: %d %d %v", n, b, err)
	}
	sp, veza := spremisteNaDisku(t)
	s.SetSpremiste(sp)
	star := primljenPrije(t, sp, veza, "cvor:ured", "prijave/16/2026", "stara prijava BP 16", 100)
	nov := primljenPrije(t, sp, veza, "cvor:ured", "prijave/16/2026", "nova prijava BP 16", 1)
	trajan := primljenPrije(t, sp, veza, "cvor:ured", "prijave/3/2026", "stara prijava BP 3", 100)
	duzi := primljenPrije(t, sp, veza, "cvor:ured", "prijave/17/2026", "prijava BP 17 s duljim rokom", 50)
	vlastit := primljenPrije(t, sp, veza, "ovdje", "prijave/16/2026", "vlastita prijava", 100)

	// bez pravila s rokom ništa se ne otpušta
	if _, err := pretplateNa(s).AddSubscription(ctxRub, pretplate.Subscription{Kind: "prijave", AreaID: 3}); err != nil {
		t.Fatal(err)
	}
	if n, _, err := s.OtpustiStare(ctxRub); n != 0 || err != nil {
		t.Errorf("bez roka: %d %v", n, err)
	}
	for _, r := range []pretplate.Subscription{{Kind: "prijave", AreaID: 16, DrziDana: 30}, {Kind: "prijave", AreaID: 17, DrziDana: 90}} {
		if _, err := pretplateNa(s).AddSubscription(ctxRub, r); err != nil {
			t.Fatal(err)
		}
	}
	n, bajtova, err := s.OtpustiStare(ctxRub)
	if err != nil || n != 1 || bajtova != int64(len("%PDF-1.4 stara prijava BP 16")) {
		t.Fatalf("otpušteno %d (%d B), %v", n, bajtova, err)
	}
	if sp.Ima(ctxRub, star) || !sp.Ima(ctxRub, nov) || !sp.Ima(ctxRub, trajan) || !sp.Ima(ctxRub, vlastit) || !sp.Ima(ctxRub, duzi) {
		t.Errorf("nakon otpuštanja: stari %v, novi %v, bez roka %v, vlastiti %v, s duljim rokom %v",
			sp.Ima(ctxRub, star), sp.Ima(ctxRub, nov), sp.Ima(ctxRub, trajan), sp.Ima(ctxRub, vlastit), sp.Ima(ctxRub, duzi))
	}

	// uredski čvor drži sve
	s.SetWantsAll(true)
	primljenPrije(t, sp, veza, "cvor:ured", "prijave/16/2026", "još jedna stara", 100)
	if n, _, err := s.OtpustiStare(ctxRub); n != 0 || err != nil {
		t.Errorf("uredski čvor otpušta: %d %v", n, err)
	}
	s.SetWantsAll(false)

	if err := sp.Zatvori(); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.OtpustiStare(ctxRub); err == nil {
		t.Error("otpuštanje iz zatvorenog spremišta bez greške")
	}
	pokvariTablicu(t, s, "subscriptions")
	if _, _, err := s.OtpustiStare(ctxRub); err == nil {
		t.Error("otpuštanje bez čitljivih pretplata bez greške")
	}
}

// Rok držanja otpušta i primljene pakete arhive, kao ostali sadržaj: paket
// je tada već ugrađen u arhivu, koja ostaje (Odluke (13. 10. 2026.)). Uz
// pravilo „sve vrste” za sva područja s godinom početka rok vrijedi i za
// pakete stranih i meteoroloških letvi, a razina „Samo kazalo” ga ne
// mijenja.
func TestRokDrzanjaOtpustaPaketeArhive(t *testing.T) {
	s := rubniCvor(t, "laptop-baranja")
	sp, veza := spremisteNaDisku(t)
	s.SetSpremiste(sp)
	paket := func(kanal, tekst string, dana int) string {
		t.Helper()
		o, err := sp.Upisi(ctxRub, "application/vnd.gocop.arhiva", []byte(tekst), "cvor:ured", sadrzaj.Veza{Entitet: "arhiva_paket", EntitetID: tekst, Uloga: "paket", Kanal: kanal})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := veza.Exec(`UPDATE sadrzaj SET primljeno = ? WHERE otisak = ?`, time.Now().UTC().AddDate(0, 0, -dana), o); err != nil {
			t.Fatal(err)
		}
		return o
	}
	stariStrani := paket("arhiva/0/0", "paket strane letve", 40)
	stari16 := paket("arhiva/16/0", "paket letve BP 16", 40)
	novi3 := paket("arhiva/3/0", "paket letve BP 3", 10)
	if _, err := pretplateNa(s).AddSubscription(ctxRub, pretplate.Subscription{YearFrom: 2025, Razina: pretplate.RazinaKazalo, DrziDana: 30}); err != nil {
		t.Fatal(err)
	}
	n, _, err := s.OtpustiStare(ctxRub)
	if err != nil || n != 2 {
		t.Fatalf("otpušteno %d paketa, %v", n, err)
	}
	if sp.Ima(ctxRub, stariStrani) || sp.Ima(ctxRub, stari16) || !sp.Ima(ctxRub, novi3) {
		t.Errorf("nakon otpuštanja: strani %v, BP 16 %v, BP 3 u roku %v", sp.Ima(ctxRub, stariStrani), sp.Ima(ctxRub, stari16), sp.Ima(ctxRub, novi3))
	}
}

// Na želje druge strane čvor šalje ono što drži i što druga strana po
// svojim pretplatama smije dobiti, najviše 200 stavki jednom razmjenom.
func TestSadrzajNaZeljeDrugeStrane(t *testing.T) {
	s := rubniCvor(t, "cop-osijek")
	if s.sadrzajZa(ctxRub, []string{"x"}, nil) != nil {
		t.Error("bez spremišta poslan sadržaj")
	}
	sp, err := sadrzaj.Otvori("")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sp.Zatvori() })
	s.SetSpremiste(sp)
	upisi := func(kanal, tekst string) string {
		t.Helper()
		o, err := sp.Upisi(ctxRub, "application/pdf", []byte(tekst), "ovdje", sadrzaj.Veza{Entitet: "prijave", EntitetID: tekst, Uloga: "izvornik", Kanal: kanal})
		if err != nil {
			t.Fatal(err)
		}
		return o
	}
	o16 := upisi("prijave/16/2026", "prijava BP 16")
	o3 := upisi("prijave/3/2026", "prijava BP 3")
	zajednicki := upisi("", "akt bez kanala")
	if s.sadrzajZa(ctxRub, nil, nil) != nil {
		t.Error("bez želja poslan sadržaj")
	}
	njihove := &Wants{Rules: pravilaIz([]pretplate.Subscription{{Kind: "prijave", AreaID: 16}})}
	stavke := s.sadrzajZa(ctxRub, []string{"nema-ga", o3, o16, zajednicki}, njihove)
	if len(stavke) != 2 || stavke[0].Otisak != o16 || stavke[0].Kanal != "prijave/16/2026" || string(stavke[0].Podaci) != "prijava BP 16" ||
		stavke[1].Otisak != zajednicki || stavke[1].Bajtova != len("akt bez kanala") {
		t.Fatalf("poslano: %+v", stavke)
	}

	var mnogo []string
	for i := 0; i < najviseSadrzajaPoRazmjeni+5; i++ {
		mnogo = append(mnogo, upisi("prijave/16/2026", fmt.Sprintf("prijava br. %d", i)))
	}
	if stavke := s.sadrzajZa(ctxRub, mnogo, nil); len(stavke) != najviseSadrzajaPoRazmjeni {
		t.Errorf("jednom razmjenom poslano %d stavki", len(stavke))
	}
}

// Od primljenog se upiše samo ono što prođe provjeru otiska; čvor bez
// spremišta ne upisuje ništa.
func TestPrimljeniSadrzajProlaziOtisak(t *testing.T) {
	s := rubniCvor(t, "laptop-baranja")
	dobar := []byte("%PDF-1.4 ispravan izvornik")
	stavke := []stavkaSadrzaja{
		{Otisak: sadrzaj.Otisak(dobar), Vrsta: "application/pdf", Kanal: "prijave/16/2026", Podaci: dobar},
		{Otisak: sadrzaj.Otisak([]byte("nešto drugo")), Vrsta: "application/pdf", Podaci: []byte("%PDF-1.4 podmetnuto")},
	}
	if n := s.primiSadrzaj(ctxRub, "ured-vukovar", stavke); n != 0 {
		t.Errorf("bez spremišta upisano %d", n)
	}
	sp, err := sadrzaj.Otvori("")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sp.Zatvori() })
	s.SetSpremiste(sp)
	if n := s.primiSadrzaj(ctxRub, "ured-vukovar", stavke); n != 1 {
		t.Errorf("upisano %d, očekivan samo ispravan", n)
	}
	if !sp.Ima(ctxRub, stavke[0].Otisak) || sp.Ima(ctxRub, stavke[1].Otisak) {
		t.Error("u spremištu je krivi sadržaj")
	}
}

// Sadržaj koji se ne da otpustiti ostaje i ne broji se, a otpuštanje
// ostalih ide dalje bez greške.
func TestOtpustanjeKojeNeProdeOstavljaSadrzaj(t *testing.T) {
	s := rubniCvor(t, "laptop-baranja")
	sp, veza := spremisteNaDisku(t)
	s.SetSpremiste(sp)
	star := primljenPrije(t, sp, veza, "cvor:ured", "prijave/16/2026", "stara prijava BP 16", 100)
	if _, err := pretplateNa(s).AddSubscription(ctxRub, pretplate.Subscription{Kind: "prijave", AreaID: 16, DrziDana: 30}); err != nil {
		t.Fatal(err)
	}
	if _, err := veza.Exec(`CREATE TRIGGER ne_otpustaj BEFORE DELETE ON sadrzaj BEGIN SELECT RAISE(ABORT, 'ne'); END`); err != nil {
		t.Fatal(err)
	}
	if n, bajtova, err := s.OtpustiStare(ctxRub); n != 0 || bajtova != 0 || err != nil {
		t.Errorf("otpušteno %d (%d B), %v", n, bajtova, err)
	}
	if !sp.Ima(ctxRub, star) {
		t.Error("sadržaj koji se nije dao otpustiti nestao je")
	}
}

// Prijavljena provjera zadržavanja čuva stari sadržaj dok ga zapis još drži
// ili kad provjera vrati grešku, a otpušta onaj koji zapisu više ne treba
func TestOtpustanjeZadrzavaPrijavljeniSadrzaj(t *testing.T) {
	s := rubniCvor(t, "laptop-baranja")
	sp, veza := spremisteNaDisku(t)
	s.SetSpremiste(sp)

	zadrzan := primljenPrije(t, sp, veza, "cvor:ured", "prijave/16/2026", "zadrzan-zapis", 100)
	greska := primljenPrije(t, sp, veza, "cvor:ured", "prijave/16/2026", "necitljiv-zapis", 100)
	otpustiv := primljenPrije(t, sp, veza, "cvor:ured", "prijave/16/2026", "gotov-zapis", 100)

	if _, err := pretplateNa(s).AddSubscription(ctxRub, pretplate.Subscription{Kind: "prijave", AreaID: 16, DrziDana: 30}); err != nil {
		t.Fatal(err)
	}
	s.PostaviZadrzavanjeSadrzaja(func(_ context.Context, _, _, id string) (bool, error) {
		switch id {
		case "zadrzan-zapis":
			return true, nil
		case "necitljiv-zapis":
			return false, errors.New("baza zauzeta")
		default:
			return false, nil
		}
	})

	n, _, err := s.OtpustiStare(ctxRub)
	if err != nil || n != 1 {
		t.Fatalf("otpušteno %d, err=%v (očekivano 1, nil)", n, err)
	}
	if !sp.Ima(ctxRub, zadrzan) || !sp.Ima(ctxRub, greska) || sp.Ima(ctxRub, otpustiv) {
		t.Errorf("stanje nakon otpuštanja: zadrzan=%v, greska=%v, otpustiv=%v",
			sp.Ima(ctxRub, zadrzan), sp.Ima(ctxRub, greska), sp.Ima(ctxRub, otpustiv))
	}
}

// Sadržaj vezan uz zapise u dva kanala šalje se i po kanalu drugog zapisa,
// po zapisu izvornika i po zapisu u zajedničkom kanalu, dok kazalo paketa
// arhive ne otvara bajtove drugog područja, a greške čitanja veza ili knjige
// ne propuštaju datoteku.
func TestSadrzajDvaKanalaIRubovi(t *testing.T) {
	s := rubniCvor(t, "cop-primjer")
	sp, veza := spremisteNaDisku(t)
	s.SetSpremiste(sp)

	// 1. isti PDF vezan uz prijavu BP 3 (prvi kanal na datoteci) i prijavu BP 16
	pdfDva := []byte("%PDF-1.4 prijava dva kanala")
	oDva, err := sp.Upisi(ctxRub, "application/pdf", pdfDva, "ovdje",
		sadrzaj.Veza{Entitet: "prijave", EntitetID: "p-3", Uloga: "slika:1", Kanal: "prijave/3/2026"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := sp.Upisi(ctxRub, "application/pdf", pdfDva, "ovdje",
		sadrzaj.Veza{Entitet: "prijave", EntitetID: "p-16", Uloga: "slika:1", Kanal: "prijave/16/2026"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.rec.RecordIn(ctxRub, s.db, "prijave/3/2026", "prijave", "p-3", map[string]string{"id": "p-3"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.rec.RecordIn(ctxRub, s.db, "prijave/16/2026", "prijave", "p-16", map[string]string{"id": "p-16"}); err != nil {
		t.Fatal(err)
	}

	// 2. isti PDF vezan uz BP 3 i uz izvornik BP 16 (u knjizi samo prijave_izvornici)
	pdfIzv := []byte("%PDF-1.4 izvornik dva kanala")
	oIzv, err := sp.Upisi(ctxRub, "application/pdf", pdfIzv, "ovdje",
		sadrzaj.Veza{Entitet: "prijave", EntitetID: "iz-3", Uloga: "izvornik", Kanal: "prijave/3/2026"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := sp.Upisi(ctxRub, "application/pdf", pdfIzv, "ovdje",
		sadrzaj.Veza{Entitet: "prijave", EntitetID: "iz-16", Uloga: "izvornik", Kanal: "prijave/16/2026"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.rec.RecordIn(ctxRub, s.db, "prijave/16/2026", "prijave_izvornici", "iz-16", map[string]string{"id": "iz-16"}); err != nil {
		t.Fatal(err)
	}

	// 3. isti PDF vezan uz BP 3 i uz opći zapis (akti u zajedničkom kanalu "")
	pdfAkt := []byte("%PDF-1.4 dopis uz akt i prijavu")
	oAkt, err := sp.Upisi(ctxRub, "application/pdf", pdfAkt, "ovdje",
		sadrzaj.Veza{Entitet: "prijave", EntitetID: "pa-3", Uloga: "izvornik", Kanal: "prijave/3/2026"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := sp.Upisi(ctxRub, "application/pdf", pdfAkt, "ovdje",
		sadrzaj.Veza{Entitet: "akti", EntitetID: "akt-1", Uloga: "izvornik", Kanal: ""}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.rec.Record(ctxRub, s.db, "akti", "akt-1", map[string]string{"id": "akt-1"}); err != nil {
		t.Fatal(err)
	}

	// 4. paket arhive za BP 3: u knjizi stoji u zajedničkom kanalu "", ali ne smije u BP 16
	oArh, err := sp.Upisi(ctxRub, "application/vnd.gocop.arhiva", []byte("paket BP 3"), "ovdje",
		sadrzaj.Veza{Entitet: "arhiva_paket", EntitetID: "primjerovo", Uloga: "paket", Kanal: "arhiva/3/0"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.rec.Record(ctxRub, s.db, "arhiva_paket", "primjerovo", map[string]string{"letva": "primjerovo"}); err != nil {
		t.Fatal(err)
	}

	// 5. vezan samo uz BP 3 (nepoznat entitet bez parnjaka izvornika)
	oSamo3, err := sp.Upisi(ctxRub, "application/pdf", []byte("samo BP 3"), "ovdje",
		sadrzaj.Veza{Entitet: "probni", EntitetID: "z-3", Uloga: "prilog", Kanal: "prijave/3/2026"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.rec.RecordIn(ctxRub, s.db, "prijave/3/2026", "probni", "z-3", map[string]string{"id": "z-3"}); err != nil {
		t.Fatal(err)
	}

	bp16 := &Wants{Rules: pravilaIz([]pretplate.Subscription{{Kind: "prijave", AreaID: 16}})}
	bp17 := &Wants{Rules: pravilaIz([]pretplate.Subscription{{Kind: "prijave", AreaID: 17}})}

	stavke16 := s.sadrzajZa(ctxRub, []string{oDva, oIzv, oAkt, oArh, oSamo3}, bp16)
	if len(stavke16) != 3 ||
		stavke16[0].Otisak != oDva || stavke16[0].Kanal != "prijave/16/2026" ||
		stavke16[1].Otisak != oIzv || stavke16[1].Kanal != "prijave/16/2026" ||
		stavke16[2].Otisak != oAkt || stavke16[2].Kanal != "" {
		t.Fatalf("BP 16 stavke: %+v", stavke16)
	}
	stavke17 := s.sadrzajZa(ctxRub, []string{oDva, oIzv, oAkt, oArh, oSamo3}, bp17)
	if len(stavke17) != 1 || stavke17[0].Otisak != oAkt || stavke17[0].Kanal != "" {
		t.Fatalf("BP 17 smije dobiti samo opći dopis uz akt: %+v", stavke17)
	}

	// grana greške: nečitljiva tablica sadrzaj_veze ne propušta sadržaj
	if _, err := veza.Exec(`DROP TABLE sadrzaj_veze`); err != nil {
		t.Fatal(err)
	}
	if got := s.sadrzajZa(ctxRub, []string{oDva}, bp16); len(got) != 0 {
		t.Errorf("nečitljive veze propustile su sadržaj: %+v", got)
	}

	// grana greške: nečitljiv redak (NULL u channel) i nečitljiva tablica record_versions
	s2 := rubniCvor(t, "cop-primjer-2")
	sp2, _ := spremisteNaDisku(t)
	s2.SetSpremiste(sp2)
	oErr, err := sp2.Upisi(ctxRub, "application/pdf", []byte("test greške knjige"), "ovdje",
		sadrzaj.Veza{Entitet: "prijave", EntitetID: "p-err", Uloga: "slika:1", Kanal: "prijave/3/2026"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s2.db.Exec(`DROP TABLE record_versions; CREATE TABLE record_versions (version_id TEXT, entity TEXT, entity_id TEXT, channel TEXT);
		INSERT INTO record_versions VALUES ('v1', 'prijave', 'p-err', NULL)`); err != nil {
		t.Fatal(err)
	}
	if got := s2.sadrzajZa(ctxRub, []string{oErr}, bp16); len(got) != 0 {
		t.Errorf("nečitljiv redak knjige propustio je sadržaj: %+v", got)
	}
	if _, err := s2.db.Exec(`DROP TABLE record_versions`); err != nil {
		t.Fatal(err)
	}
	if got := s2.sadrzajZa(ctxRub, []string{oErr}, bp16); len(got) != 0 {
		t.Errorf("nedostajuća knjiga propustila je sadržaj: %+v", got)
	}
}

// BenchmarkKanaliZapisa700k provjerava plan upita i brzinu čitanja kanala
// jednog zapisa na knjizi od 700 tisuća verzija.
func BenchmarkKanaliZapisa700k(b *testing.B) {
	put := filepath.Join(b.TempDir(), "velika.db")
	db, err := sql.Open("sqlite", put)
	if err != nil {
		b.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	for _, p := range []string{`PRAGMA journal_mode=OFF`, `PRAGMA synchronous=OFF`, `PRAGMA temp_store=MEMORY`} {
		if _, err := db.Exec(p); err != nil {
			b.Fatal(err)
		}
	}
	if _, err := db.Exec(`CREATE TABLE record_versions (
		version_id TEXT PRIMARY KEY, entity TEXT NOT NULL, entity_id TEXT NOT NULL,
		node_id TEXT NOT NULL, supersedes TEXT NOT NULL DEFAULT '', archived INTEGER NOT NULL DEFAULT 0,
		payload TEXT NOT NULL, created_at DATETIME NOT NULL, schema_version INTEGER NOT NULL DEFAULT 1,
		channel TEXT NOT NULL DEFAULT '', potpis TEXT NOT NULL DEFAULT '', kljuc_autora TEXT NOT NULL DEFAULT '',
		primljeno DATETIME);
		CREATE INDEX idx_versions_entity ON record_versions(entity, entity_id, version_id);
		CREATE INDEX idx_versions_node ON record_versions(node_id, version_id);
		CREATE INDEX idx_versions_shema ON record_versions(entity, schema_version) WHERE schema_version > 1;
		CREATE INDEX idx_versions_arhivirane ON record_versions(entity, entity_id, version_id) WHERE archived = 1;
		CREATE INDEX idx_versions_nestale ON record_versions(entity, entity_id, version_id) WHERE supersedes > version_id;`); err != nil {
		b.Fatal(err)
	}
	const ukupno = 700_000
	const prijava = 2_000
	tx, err := db.Begin()
	if err != nil {
		b.Fatal(err)
	}
	stmt, err := tx.Prepare(`INSERT INTO record_versions (version_id, entity, entity_id, node_id, payload, created_at, channel) VALUES (?, ?, ?, 'cvor-1', '{}', '2026-06-01 00:00:00', ?)`)
	if err != nil {
		b.Fatal(err)
	}
	for i := range ukupno - prijava {
		if _, err := stmt.Exec(fmt.Sprintf("01950000-%04x-7000-8000-%012x", i>>16, i), "readings", fmt.Sprintf("r-%d", i%350_000), fmt.Sprintf("ocitanja/%d/2026", (i%20)+1)); err != nil {
			b.Fatal(err)
		}
	}
	for i := range prijava / 2 {
		ch := fmt.Sprintf("prijave/%d/2026", (i%20)+1)
		if _, err := stmt.Exec(fmt.Sprintf("01960000-0000-7000-8000-%012x", i), "prijave", fmt.Sprintf("p-%d", i), ch); err != nil {
			b.Fatal(err)
		}
		if _, err := stmt.Exec(fmt.Sprintf("01960001-0000-7000-8000-%012x", i), "prijave_izvornici", fmt.Sprintf("p-%d", i), ch); err != nil {
			b.Fatal(err)
		}
	}
	if err := stmt.Close(); err != nil {
		b.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		b.Fatal(err)
	}
	if _, err := db.Exec(`ANALYZE`); err != nil {
		b.Fatal(err)
	}
	var broj int
	if err := db.QueryRow(`SELECT COUNT(*) FROM record_versions`).Scan(&broj); err != nil || broj != ukupno {
		b.Fatalf("broj verzija: %d %v", broj, err)
	}
	rows, err := db.Query(`EXPLAIN QUERY PLAN SELECT channel FROM record_versions WHERE entity = ? AND entity_id = ? ORDER BY version_id DESC`, "prijave", "p-500")
	if err != nil {
		b.Fatal(err)
	}
	for rows.Next() {
		var id, parent, notused int
		var detail string
		if err := rows.Scan(&id, &parent, &notused, &detail); err != nil {
			b.Fatal(err)
		}
		b.Logf("EXPLAIN QUERY PLAN (%d redaka): %s", broj, detail)
	}
	_ = rows.Close()

	s := &Service{db: db}
	b.ResetTimer()
	for i := range b.N {
		kanali, err := s.kanaliZapisa(ctxRub, "prijave", fmt.Sprintf("p-%d", i%(prijava/2)))
		if err != nil || len(kanali) != 1 {
			b.Fatalf("kanaliZapisa: %v %v", kanali, err)
		}
	}
}
