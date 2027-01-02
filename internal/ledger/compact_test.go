package ledger

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

// Sažimanje ostavlja zadnju verziju svakog zapisa i spomenike obrisanih;
// starije verzije istog zapisa nestaju, granica razmjene ostaje ista.
func TestSazimanjeOstavljaZadnjuVerzijuISpomenike(t *testing.T) {
	db := openTestDB(t)
	rec := New(db, "ured")
	ctx := context.Background()

	for _, prag := range []int{600, 610, 620} {
		if _, err := rec.Record(ctx, db, "stations", "st-1", probni{"Županja", prag}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := rec.Record(ctx, db, "stations", "st-2", probni{"Dalj", 500}); err != nil {
		t.Fatal(err)
	}
	if _, err := rec.Archive(ctx, db, "stations", "st-2", probni{"Dalj", 500}); err != nil {
		t.Fatal(err)
	}
	// sve je "staro": pomakni nastanak u prošlost
	if _, err := db.Exec(`UPDATE record_versions SET created_at = ?`, time.Now().AddDate(0, 0, -200)); err != nil {
		t.Fatal(err)
	}

	before, _ := rec.Frontier(ctx)
	if n, err := rec.Compactable(ctx, time.Now().AddDate(0, 0, -90)); err != nil || n != 3 {
		t.Fatalf("za brisanje bi trebale biti 3 verzije, javljeno %d (%v)", n, err)
	}
	n, err := rec.Compact(ctx, time.Now().AddDate(0, 0, -90))
	if err != nil || n != 3 {
		t.Fatalf("sažimanje: obrisano %d, %v", n, err)
	}

	latest, _ := rec.Latest(ctx, "stations", "st-1")
	if latest == nil || latest.Payload == nil {
		t.Fatal("zadnja verzija st-1 mora ostati")
	}
	var p probni
	if err := json.Unmarshal(latest.Payload, &p); err != nil || p.Prag != 620 {
		t.Errorf("zadnja verzija st-1 = %+v", p)
	}
	tomb, _ := rec.Latest(ctx, "stations", "st-2")
	if tomb == nil || !tomb.Archived {
		t.Error("spomenik obrisanog zapisa mora ostati")
	}
	hist, _ := rec.History(ctx, "stations", "st-1")
	if len(hist) != 1 {
		t.Errorf("povijest st-1 nakon sažimanja: %d verzija, očekivana 1", len(hist))
	}
	after, _ := rec.Frontier(ctx)
	if before["ured"] != after["ured"] {
		t.Errorf("granica se sažimanjem ne smije pomaknuti: %s → %s", before["ured"], after["ured"])
	}
	st, _ := rec.Stats(ctx)
	if st.Versions != 2 || st.Records != 2 || st.Tombstones != 1 {
		t.Errorf("brojke nakon sažimanja: %+v", st)
	}
}

// Prorjeđivanje briše stara izdanja cijela, a zadnju verziju autora ostavlja
// da se granica razmjene ne pomakne.
func TestProrjedjivanjeCuvaGranicu(t *testing.T) {
	db := openTestDB(t)
	rec := New(db, "ured")
	ctx := context.Background()
	for _, sat := range []string{"1", "2", "3"} {
		if _, err := rec.Record(ctx, db, "prognoza_izdanje", sat, probni{"izdanje", 1}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := rec.Record(ctx, db, "stations", "st-1", probni{"Batina", 600}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE record_versions SET created_at = ?`, time.Now().AddDate(0, 0, -30)); err != nil {
		t.Fatal(err)
	}
	before, _ := rec.Frontier(ctx)
	n, err := rec.Prorijedi(ctx, "prognoza_izdanje", time.Now().AddDate(0, 0, -14))
	if err != nil || n != 3 {
		t.Fatalf("prorjeđivanje: obrisano %d, %v", n, err)
	}
	if st, _ := rec.Latest(ctx, "stations", "st-1"); st == nil {
		t.Error("ostali entiteti moraju ostati")
	}
	if after, _ := rec.Frontier(ctx); before["ured"] != after["ured"] {
		t.Errorf("granica se pomaknula: %s → %s", before["ured"], after["ured"])
	}
	// kad je izdanje zadnje što je autor zapisao, ono ostaje
	if _, err := rec.Record(ctx, db, "prognoza_izdanje", "4", probni{"izdanje", 1}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE record_versions SET created_at = ?`, time.Now().AddDate(0, 0, -30)); err != nil {
		t.Fatal(err)
	}
	if n, _ := rec.Prorijedi(ctx, "prognoza_izdanje", time.Now().AddDate(0, 0, -14)); n != 0 {
		t.Errorf("zadnja verzija autora obrisana (%d)", n)
	}
}

// Zamijenjene verzije kazala nestaju odmah, zadnja svakog zapisa ostaje, a
// granica razmjene se ne pomiče.
func TestProrijediZamijenjene(t *testing.T) {
	db := openTestDB(t)
	rec := New(db, "ured")
	ctx := context.Background()
	for i := 0; i < 5; i++ {
		if _, err := rec.Record(ctx, db, "arhiva_paket", "botovo", probni{"botovo", i}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := rec.Record(ctx, db, "arhiva_paket", "osijek", probni{"osijek", 1}); err != nil {
		t.Fatal(err)
	}
	if _, err := rec.Record(ctx, db, "stations", "st-1", probni{"Batina", 600}); err != nil {
		t.Fatal(err)
	}
	if _, err := rec.Record(ctx, db, "stations", "st-1", probni{"Batina", 610}); err != nil {
		t.Fatal(err)
	}
	before, _ := rec.Frontier(ctx)
	n, err := rec.ProrijediZamijenjene(ctx, "arhiva_paket")
	if err != nil || n != 4 {
		t.Fatalf("obrisano %d (%v), očekivano 4", n, err)
	}
	if h, _ := rec.History(ctx, "arhiva_paket", "botovo"); len(h) != 1 {
		t.Errorf("botovo: %d verzija", len(h))
	}
	if h, _ := rec.History(ctx, "stations", "st-1"); len(h) != 2 {
		t.Errorf("drugi entitet dirnut: %d verzija", len(h))
	}
	if after, _ := rec.Frontier(ctx); before["ured"] != after["ured"] {
		t.Error("granica se pomaknula")
	}
}

// Sažimanje s popisom zapisa koje čuva: njihove starije verzije ostaju, a
// ostali zapisi se sažimaju kao i inače
func TestSazimanjeCuvaNavedeneZapise(t *testing.T) {
	db := openTestDB(t)
	rec := New(db, "ured")
	ctx := context.Background()
	for _, id := range []string{"st-1", "st-2", "st-3"} {
		for _, prag := range []int{600, 610} {
			if _, err := rec.Record(ctx, db, "stations", id, probni{"Županja", prag}); err != nil {
				t.Fatal(err)
			}
		}
	}
	if _, err := db.Exec(`UPDATE record_versions SET created_at = ?`, time.Now().AddDate(0, 0, -200)); err != nil {
		t.Fatal(err)
	}
	n, err := rec.CompactOsim(ctx, time.Now().AddDate(0, 0, -90), []string{"st-1", "st-3"})
	if err != nil || n != 1 {
		t.Fatalf("sažimanje: obrisano %d, %v", n, err)
	}
	for id, ocekivano := range map[string]int{"st-1": 2, "st-2": 1, "st-3": 2} {
		if hist, _ := rec.History(ctx, "stations", id); len(hist) != ocekivano {
			t.Errorf("povijest %s: %d verzija, očekivano %d", id, len(hist), ocekivano)
		}
	}
	db.Close()
	if _, err := rec.CompactOsim(ctx, time.Now(), nil); err == nil {
		t.Error("sažimanje zatvorene baze nije javilo grešku")
	}
}

// PopisSazimljivih, ObrisiVerzijeUPaketima i NepregledaniIspravciIn rade nad
// transakcijom samo za čitanje, brišu u više paketa i pri prekidu na pola
// ostavljaju ispravnu knjigu.
func TestPopisSazimljivihIObrisiUPaketima(t *testing.T) {
	db := openTestDB(t)
	// kao u programu: čitanje ispod ne smije zaustaviti brisanje paketa
	if _, err := db.Exec(`PRAGMA journal_mode = WAL`); err != nil {
		t.Fatal(err)
	}
	rec := New(db, "ured")
	ctx := context.Background()
	for i := range 6 {
		if _, err := rec.Record(ctx, db, "stations", "st-tx", probni{"Primjerovo", 500 + i}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(`UPDATE record_versions SET created_at = ?`, time.Now().AddDate(0, 0, -200)); err != nil {
		t.Fatal(err)
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	ispravci, err := rec.NepregledaniIspravciIn(ctx, tx)
	if err != nil || len(ispravci) != 0 {
		t.Fatalf("NepregledaniIspravciIn: %v %v", ispravci, err)
	}
	rok := time.Now().AddDate(0, 0, -90)
	ids, err := rec.PopisSazimljivih(ctx, tx, rok, nil)
	if err != nil || len(ids) != 5 {
		t.Fatalf("PopisSazimljivih: %d (%v), očekivano 5", len(ids), err)
	}
	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	// Brisanje u više paketa (veličina 2): prvih 5 verzija odlazi u 3 paketa.
	n, err := rec.obrisiVerzijeUPaketima(ctx, ids, 2, time.Millisecond)
	if err != nil || n != 5 {
		t.Fatalf("obrisiVerzijeUPaketima: obrisano %d, err=%v", n, err)
	}
	if hist, err := rec.History(ctx, "stations", "st-tx"); err != nil || len(hist) != 1 {
		t.Fatalf("ostalo %d verzija (%v), očekivana 1", len(hist), err)
	}
	// Javna metoda ObrisiVerzijeUPaketima na praznom popisu i s jednim paketom.
	if n, err := rec.ObrisiVerzijeUPaketima(ctx, nil); err != nil || n != 0 {
		t.Fatalf("prazni ObrisiVerzijeUPaketima: %d %v", n, err)
	}
	for i := range 4 {
		if _, err := rec.Record(ctx, db, "stations", "st-prekid", probni{"Primjerovo", 600 + i}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(`UPDATE record_versions SET created_at = ?`, time.Now().AddDate(0, 0, -200)); err != nil {
		t.Fatal(err)
	}
	idsPrekid, err := rec.PopisSazimljivih(ctx, db, rok, nil)
	if err != nil || len(idsPrekid) != 3 {
		t.Fatalf("PopisSazimljivih (prekid): %d %v", len(idsPrekid), err)
	}
	// Otkazan kontekst za vrijeme predaha između prvog i drugog paketa: prvi
	// paket je obrisan, ostali nisu, a knjiga ostaje ispravna.
	prekinut, odustani := context.WithCancel(ctx)
	var prekinutN int64
	var prekinutErr error
	gotovo := make(chan struct{})
	go func() {
		defer close(gotovo)
		prekinutN, prekinutErr = rec.obrisiVerzijeUPaketima(prekinut, idsPrekid, 1, 20*time.Second)
	}()
	kraj := time.Now().Add(20 * time.Second)
	for time.Now().Before(kraj) {
		var ostalo int
		if err := db.QueryRow(`SELECT COUNT(*) FROM record_versions WHERE version_id = ?`, idsPrekid[0]).Scan(&ostalo); err == nil && ostalo == 0 {
			break
		}
		time.Sleep(time.Millisecond)
	}
	odustani()
	<-gotovo
	if !errors.Is(prekinutErr, context.Canceled) || prekinutN != 1 {
		t.Fatalf("prekid između paketa: n=%d err=%v", prekinutN, prekinutErr)
	}
	if n, err := rec.obrisiVerzijeUPaketima(prekinut, idsPrekid[1:], 1, 0); err == nil || n != 0 {
		t.Errorf("otkazan kontekst prije prvog paketa: n=%d err=%v", n, err)
	}
	// Verzija s popisa koja je u međuvremenu postala zadnja ne smije se obrisati.
	zadnjaPrekid, err := rec.Latest(ctx, "stations", "st-prekid")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`DELETE FROM record_versions WHERE version_id = ?`, zadnjaPrekid.VersionID); err != nil {
		t.Fatal(err)
	}
	if n, err := rec.ObrisiVerzijeUPaketima(ctx, idsPrekid[1:]); err != nil || n != 1 {
		t.Errorf("kad najnovija nestane, smije se obrisati samo starija (1), a ne zadnja preostala: n=%d err=%v", n, err)
	}
	if ostalo, err := rec.History(ctx, "stations", "st-prekid"); err != nil || len(ostalo) != 1 {
		t.Fatalf("zadnja preostala verzija nestala: %d (%v)", len(ostalo), err)
	}
	// Ponovno dodaj noviju verziju za provjeru okidača.
	if _, err := rec.Record(ctx, db, "stations", "st-prekid", probni{"Primjerovo", 699}); err != nil {
		t.Fatal(err)
	}
	// Greška čitanja retka u PopisSazimljivih (NULL umjesto teksta).
	if _, err := rec.PopisSazimljivih(ctx, nullVerzijaExecer{db}, rok, nil); err == nil {
		t.Error("PopisSazimljivih na nečitljivom retku nije javio grešku")
	}
	// Okidač koji odbija brisanje vraća grešku iz ObrisiVerzijeUPaketima, a
	// naknadno zatvorena baza vraća grešku iz PopisSazimljivih.
	if _, err := db.Exec(`CREATE TRIGGER odbij_brisanje BEFORE DELETE ON record_versions BEGIN SELECT RAISE(ABORT, 'ne'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := rec.ObrisiVerzijeUPaketima(ctx, idsPrekid[1:]); err == nil {
		t.Error("ObrisiVerzijeUPaketima uz odbijeno brisanje nije javio grešku")
	}
	if latest, err := rec.Latest(ctx, "stations", "st-prekid"); err != nil || latest == nil {
		t.Fatalf("zadnja verzija nakon prekida mora ostati: %v %v", latest, err)
	}
	// Neispravna tablica vraća grešku iz PopisSazimljivih i CompactOsim.
	if _, err := db.Exec(`DROP TRIGGER odbij_brisanje`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`DROP TABLE record_versions`); err != nil {
		t.Fatal(err)
	}
	if _, err := rec.PopisSazimljivih(ctx, db, rok, nil); err == nil {
		t.Error("PopisSazimljivih bez tablice record_versions nije javio grešku")
	}
	if _, err := rec.CompactOsim(ctx, rok, nil); err == nil {
		t.Error("CompactOsim bez tablice record_versions nije javio grešku")
	}
	db.Close()
	if _, err := rec.PopisSazimljivih(ctx, db, rok, nil); err == nil {
		t.Error("PopisSazimljivih na zatvorenoj bazi nije javio grešku")
	}
}

type nullVerzijaExecer struct{ *sql.DB }

func (n nullVerzijaExecer) QueryContext(ctx context.Context, q string, args ...any) (*sql.Rows, error) {
	if strings.HasPrefix(q, "SELECT version_id FROM record_versions WHERE ") {
		return n.DB.QueryContext(ctx, `SELECT NULL`)
	}
	return n.DB.QueryContext(ctx, q, args...)
}

// Pravilo ZadrziPo: entitet zadržava i zadnju verziju svake vrijednosti
// ključa u sadržaju (npr. svake ovjere akta), a ne samo zadnju verziju
// zapisa; starije verzije iste vrijednosti i dalje nestaju, a ostali
// entiteti sažimaju se kao prije.
func TestSazimanjeZadrzavaZadnjuVerzijuPoKljucu(t *testing.T) {
	db := openTestDB(t)
	rec := New(db, "ured")
	ctx := context.Background()
	var akt []string
	for _, sadrzaj := range []map[string]any{
		{"status": "NACRT"},
		{"status": "OVJEREN", "ovjera_kod": "K1"},
		{"status": "OVJEREN", "ovjera_kod": "K1", "storno": true},
		{"status": "OVJEREN", "ovjera_kod": "K2"},
		{"status": "NACRT"},
	} {
		id, err := rec.Record(ctx, db, "akti", "a-1", sadrzaj)
		if err != nil {
			t.Fatal(err)
		}
		akt = append(akt, id)
	}
	for _, x := range []struct {
		id   string
		prag int
	}{{"st-1", 600}, {"st-1", 610}, {"st-2", 500}} {
		if _, err := rec.Record(ctx, db, "stations", x.id, probni{"Županja", x.prag}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(`UPDATE record_versions SET created_at = ?`, time.Now().AddDate(0, 0, -200)); err != nil {
		t.Fatal(err)
	}
	rok := time.Now().AddDate(0, 0, -90)
	pravila := []ZadrziPo{{Entity: "akti", Kljuc: "$.ovjera_kod"}}

	if n, err := rec.Compactable(ctx, rok); err != nil || n != 5 {
		t.Fatalf("bez pravila za brisanje su 4 verzije akta i 1 vodomjera, javljeno %d (%v)", n, err)
	}
	if n, err := rec.Compactable(ctx, rok, pravila...); err != nil || n != 3 {
		t.Fatalf("uz pravilo za brisanje su prvi nacrt, prva verzija ovjere K1 i stari vodomjer, javljeno %d (%v)", n, err)
	}
	if n, err := rec.Compactable(ctx, rok, ZadrziPo{Entity: "akti"}); err != nil || n != 1 {
		t.Fatalf("uz akte koji se ne sažimaju za brisanje je samo stari vodomjer, javljeno %d (%v)", n, err)
	}
	if n, err := rec.Compact(ctx, rok, pravila...); err != nil || n != 3 {
		t.Fatalf("sažimanje uz pravilo: obrisano %d, %v", n, err)
	}
	hist, err := rec.History(ctx, "akti", "a-1")
	if err != nil {
		t.Fatal(err)
	}
	var ostale []string
	for _, v := range hist {
		ostale = append(ostale, v.VersionID)
	}
	if len(ostale) != 3 || ostale[0] != akt[4] || ostale[1] != akt[3] || ostale[2] != akt[2] {
		t.Errorf("akt zadržava zadnji nacrt i zadnju verziju ovjera K2 i K1: %v (verzije %v)", ostale, akt)
	}
	if h, _ := rec.History(ctx, "stations", "st-1"); len(h) != 1 {
		t.Errorf("ostali entiteti sažimaju se kao prije: %d verzija", len(h))
	}
}

// Sadržaj koji SQLite ne može pročitati kao JSON (preduboko ugniježđen)
// uspoređuje se cijeli: različiti ostaju, a od istih zadnji
func TestSazimanjePredubokSadrzaj(t *testing.T) {
	db := openTestDB(t)
	rec := New(db, "a")
	ctx := context.Background()
	dubok := func(ime string) json.RawMessage {
		return json.RawMessage(`{"ime":"` + ime + `","x":` + strings.Repeat("[", 1200) + strings.Repeat("]", 1200) + `}`)
	}
	var valjan int
	if err := db.QueryRow(`SELECT json_valid(?)`, string(dubok("a"))).Scan(&valjan); err != nil || valjan != 0 {
		t.Fatalf("SQLite sadržaj čita: %d, %v", valjan, err)
	}
	for _, x := range []json.RawMessage{dubok("a"), dubok("b"), dubok("a"), json.RawMessage(`{}`)} {
		if _, err := rec.Record(ctx, db, "potvrde", "p-1", x); err != nil {
			t.Fatal(err)
		}
	}
	if n, err := rec.Compact(ctx, time.Now().Add(time.Hour), ZadrziPo{Entity: "potvrde", Kljuc: "$"}); err != nil || n != 1 {
		t.Errorf("obrisano %d, očekivana 1: %v", n, err)
	}
	povijest, err := rec.History(ctx, "potvrde", "p-1")
	if err != nil || len(povijest) != 3 {
		t.Errorf("ostalo %d verzija, očekivane 3: %v", len(povijest), err)
	}
	// ni verzija kojoj je vrijednost puta jednaka tekstu nečitljive nije ista
	for _, x := range []any{map[string]string{"kod": string(dubok("a"))}, dubok("a"), json.RawMessage(`{}`)} {
		if _, err := rec.Record(ctx, db, "ovjere", "o-1", x); err != nil {
			t.Fatal(err)
		}
	}
	if n, err := rec.Compact(ctx, time.Now().Add(time.Hour), ZadrziPo{Entity: "potvrde", Kljuc: "$"}, ZadrziPo{Entity: "ovjere", Kljuc: "$.kod"}); err != nil || n != 0 {
		t.Errorf("obrisano %d, očekivana 0: %v", n, err)
	}
}

// Potpisan zapis upisuje se i iza verzije novije sheme, živ i kao spomenik, a
// običan ne
func TestPotpisanZapisIzaNovijeSheme(t *testing.T) {
	db := openTestDB(t)
	rec := New(db, "stari")
	ctx := context.Background()
	novijaVerzija(t, rec, "potpisani", "p-1", `{"novo":1}`, 99)
	izaZadnje := func(ctx context.Context, tx Execer, entitet, zapis string, sadrzaj any) (string, error) {
		zadnja, err := rec.Latest(ctx, entitet, zapis)
		if err != nil {
			return "", err
		}
		return rec.ArchiveNakon(ctx, tx, "", entitet, zapis, sadrzaj, zadnja.VersionID)
	}
	for ime, upisi := range map[string]func(context.Context, Execer, string, string, any) (string, error){
		"upis": rec.Record, "spomenik": rec.Archive, "spomenik iza zadnje": izaZadnje,
	} {
		if _, err := upisi(ctx, db, "potpisani", "p-1", stariZapis{Naziv: "x"}); !errors.Is(err, ErrNovijaShema) {
			t.Errorf("običan %s: %v", ime, err)
		}
	}
	for i, x := range []struct {
		upisi    func(context.Context, Execer, string, string, any) (string, error)
		arhivira bool
	}{{rec.RecordPotpisan, false}, {rec.ArchivePotpisan, true}} {
		zapis := []string{"p-1", "p-2"}[i]
		if i > 0 {
			novijaVerzija(t, rec, "potpisani", zapis, `{"novo":1}`, 99)
		}
		prethodna, err := rec.Latest(ctx, "potpisani", zapis)
		if err != nil {
			t.Fatal(err)
		}
		id, err := x.upisi(ctx, db, "potpisani", zapis, stariZapis{Naziv: "x"})
		if err != nil {
			t.Fatal(err)
		}
		if v, err := rec.Latest(ctx, "potpisani", zapis); err != nil || v.VersionID != id || v.Archived != x.arhivira || v.SchemaVersion != 1 ||
			prethodna.SchemaVersion != 99 || v.Supersedes != prethodna.VersionID {
			t.Errorf("zadnja verzija: %+v, %v", v, err)
		}
	}
}

// Pravilo za cijeli sadržaj razlikuje i ono što se u JSON-u čita kao isti
// tekst (objekt i niz znakova s istim sadržajem), a svako pravilo i kanal: od
// više verzija ostaje po jedna svakog oblika u svakom kanalu
func TestSazimanjeRazlikujeOblikIKanal(t *testing.T) {
	const objekt = `{"id":"p-1","potpis":"abc"}`
	niz, err := json.Marshal(objekt)
	if err != nil {
		t.Fatal(err)
	}
	for ime, x := range map[string]struct {
		kljuc, sadrzaj, kanal string
		ostaje                bool
	}{
		"niz znakova":           {"$", string(niz), "", true},
		"drugi kanal":           {"$", objekt, "primjer/7/2026", true},
		"drugi kanal, po putu":  {"$.potpis", objekt, "primjer/7/2026", true},
		"isti sadržaj":          {"$", objekt, "", false},
		"isti sadržaj, po putu": {"$.potpis", objekt, "", false},
	} {
		db := openTestDB(t)
		rec := New(db, "a")
		ctx := context.Background()
		upisi := func(kanal, entitet, sadrzaj string) string {
			t.Helper()
			id, err := rec.RecordIn(ctx, db, kanal, entitet, "p-1", json.RawMessage(sadrzaj))
			if err != nil {
				t.Fatal(err)
			}
			return id
		}
		prva := upisi("", "potvrde", objekt)
		upisi(x.kanal, "potvrde", x.sadrzaj)
		upisi("", "potvrde", `{"kraj":1}`)
		upisi(x.kanal, "drugo", `{}`)
		if _, err := rec.Compact(ctx, time.Now().Add(time.Hour), ZadrziPo{Entity: "potvrde", Kljuc: x.kljuc}); err != nil {
			t.Fatal(err)
		}
		var n int
		if err := db.QueryRow(`SELECT COUNT(*) FROM record_versions WHERE version_id = ?`, prva).Scan(&n); err != nil || (n == 1) != x.ostaje {
			t.Errorf("%s: ostalo %d, očekivano da ostaje: %v (%v)", ime, n, x.ostaje, err)
		}
	}
}

// Pravilo bez ključa ostavlja svaku verziju entiteta, i kad su dvije istog
// sadržaja; ostali se entiteti sažimaju kao prije.
func TestSazimanjePravilomBezKljucaCuvaSveVerzije(t *testing.T) {
	db := openTestDB(t)
	rec := New(db, "ured")
	ctx := context.Background()
	for _, entitet := range []string{"prijave", "stations"} {
		for _, prag := range []int{600, 600, 610, 610} {
			if _, err := rec.Record(ctx, db, entitet, "p-1", probni{"Proba", prag}); err != nil {
				t.Fatal(err)
			}
		}
	}
	if _, err := db.Exec(`UPDATE record_versions SET created_at = ?`, time.Now().AddDate(0, 0, -200)); err != nil {
		t.Fatal(err)
	}
	rok, pravilo := time.Now().AddDate(0, 0, -90), ZadrziPo{Entity: "prijave"}
	if n, err := rec.Compactable(ctx, rok, pravilo); err != nil || n != 3 {
		t.Errorf("za brisanje su tri verzije druge vrste zapisa, javljeno %d (%v)", n, err)
	}
	if n, err := rec.Compact(ctx, rok, pravilo); err != nil || n != 3 {
		t.Errorf("obrisano %d (%v), očekivano 3", n, err)
	}
	for entitet, ocekivano := range map[string]int{"prijave": 4, "stations": 1} {
		if h, err := rec.History(ctx, entitet, "p-1"); err != nil || len(h) != ocekivano {
			t.Errorf("%s: %d verzija (%v), očekivano %d", entitet, len(h), err, ocekivano)
		}
	}
}

// Pravilo SPrethodnicima uz ključ "$" čuva i stariju verziju jednakog
// sadržaja kad se kasnija verzija nastavlja na nju (supersedes), dok istu
// takvu nevezanu verziju sažima.
func TestSazimanjeSPrethodnicimaCuvaReference(t *testing.T) {
	db := openTestDB(t)
	rec := New(db, "ured")
	ctx := context.Background()
	vNevezana, err := rec.Record(ctx, db, "upisi", "u-1", probni{"Proba", 100})
	if err != nil {
		t.Fatal(err)
	}
	// druga verzija jednakog sadržaja, ali s praznim supersedes (kao ponovljen uvoz)
	vSpojA := "01a00000-0000-7000-8000-000000000002"
	vIzmA := "01a00000-0000-7000-8000-000000000003"
	vSpojB := "01a00000-0000-7000-8000-000000000004"
	vIzmB := "01a00000-0000-7000-8000-000000000005"
	if _, err := db.Exec(`UPDATE record_versions SET version_id = '01a00000-0000-7000-8000-000000000001' WHERE version_id = ?`, vNevezana); err != nil {
		t.Fatal(err)
	}
	jsonZa := func(v int) string {
		b, err := json.Marshal(probni{"Proba", v})
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	for _, r := range []struct {
		id, sup, cvor, payload string
	}{
		{vSpojA, "", "ured", jsonZa(100)},
		{vIzmA, vSpojA, "ured", jsonZa(200)},
		{vSpojB, "", "teren", jsonZa(100)},
		{vIzmB, vSpojB, "teren", jsonZa(300)},
	} {
		if _, err := db.Exec(`INSERT INTO record_versions (version_id, entity, entity_id, node_id, supersedes, archived, payload, created_at, schema_version, channel)
			VALUES (?, 'upisi', 'u-1', ?, ?, 0, ?, ?, 1, '')`, r.id, r.cvor, r.sup, r.payload, time.Now().AddDate(0, 0, -200)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(`UPDATE record_versions SET created_at = ?`, time.Now().AddDate(0, 0, -200)); err != nil {
		t.Fatal(err)
	}
	rok := time.Now().AddDate(0, 0, -90)
	pravilo := ZadrziPo{Entity: "upisi", Kljuc: "$", SPrethodnicima: true}
	if n, err := rec.Compact(ctx, rok, pravilo); err != nil || n != 1 {
		t.Fatalf("obrisano %d (%v), očekivano 1 (samo nevezana starija verzija)", n, err)
	}
	hist, err := rec.History(ctx, "upisi", "u-1")
	if err != nil || len(hist) != 4 {
		t.Fatalf("ostalo %d verzija (%v), očekivano 4", len(hist), err)
	}
}
