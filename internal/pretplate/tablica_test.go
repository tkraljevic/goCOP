package pretplate

// Tablica pretplata na jednom računalu, bez mreže: upis pravila u bazu i
// što se ne može upisati. Opis pravila i koji kanal pokriva su u
// pretplate_test.go, a brisanje kanala u peers.

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"gocop/internal/db"
	"gocop/internal/ledger"
)

var ctxRub = context.Background()

// probnaTablica su pretplate nad praznom bazom iz predloška
func probnaTablica(t *testing.T) *Tablica {
	t.Helper()
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "gocop.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { baza.Close() })
	return NovaTablica(baza, nil)
}

var brojKvarova int

// kvarUpisa: okidač koji odbije upis u tablicu
func kvarUpisa(t *testing.T, baza *sql.DB, dogadjaj, tablica string) {
	t.Helper()
	brojKvarova++
	q := fmt.Sprintf(`CREATE TRIGGER kvar_%d BEFORE %s ON %s BEGIN SELECT RAISE(ABORT, 'namjerni kvar'); END`, brojKvarova, dogadjaj, tablica)
	if _, err := baza.Exec(q); err != nil {
		t.Fatal(err)
	}
}

// Stranica pretplata nudi arhivu vodostaja kao vrstu: pravilo se upisuje i
// čita kao „arhiva vodostaja … cijela povijest”. Razina sadržaja za paket ne
// vrijedi, pa se pravilo samo za arhivu pamti sa „Sve” i opis ne kaže
// „samo kazalo”; rok držanja ostaje. Ne vrijede ni godine: pravilo ih ne
// pamti, pa se ista arhiva s godinom i bez nje ne dodaje dvaput, a godine
// obrnutim redom za arhivu nisu greška.
func TestPretplataNaArhivuSeUpisuje(t *testing.T) {
	s := probnaTablica(t)
	r, err := s.AddSubscription(ctxRub, Subscription{Kind: ledger.ChannelArhiva, AreaID: 16, YearFrom: 2026, Razina: RazinaKazalo, DrziDana: 30})
	if err != nil {
		t.Fatalf("pretplata na arhivu: %v", err)
	}
	if got := r.Label(); got != "arhiva vodostaja, BP 16, cijela povijest, sadržaj 30 dana" {
		t.Errorf("opis pravila: %q", got)
	}
	if l, err := s.ListSubscriptions(ctxRub); err != nil || len(l) != 1 || l[0].Razina != RazinaSve || l[0].DrziDana != 30 || l[0].YearFrom != 0 || l[0].YearTo != 0 {
		t.Errorf("upisano pravilo: %+v %v", l, err)
	}
	if _, err := s.AddSubscription(ctxRub, Subscription{Kind: ledger.ChannelArhiva, AreaID: 16, DrziDana: 30}); !errors.Is(err, ErrIstoPravilo) {
		t.Errorf("ista arhiva bez godine: %v", err)
	}
	if r, err := s.AddSubscription(ctxRub, Subscription{Kind: ledger.ChannelArhiva, AreaID: 17, YearFrom: 2026, YearTo: 2024}); err != nil || r.YearFrom != 0 || r.YearTo != 0 {
		t.Errorf("arhiva s godinama obrnutim redom: %+v %v", r, err)
	}
	if _, err := s.AddSubscription(ctxRub, Subscription{Kind: ledger.ChannelArhiva, Razina: "puno"}); err == nil {
		t.Error("pravilo samo za arhivu s nepoznatom razinom je upisano")
	}
	pravila, err := s.Pravila(ctxRub)
	if err != nil {
		t.Fatal(err)
	}
	prati, err := s.Prati(ctxRub, pravila)
	if err != nil || !prati("arhiva/16/0") || prati("ocitanja/16/2026") {
		t.Errorf("pretplata na arhivu pokriva krivo: %s %v", pravila, err)
	}
}

// Pretplata s nepoznatom vrstom ili razinom, ili s godinama obrnutim redom,
// ne upisuje se; ostalo se svede na zapisani oblik (razina "sve", sektor
// velikim slovima, negativan rok je trajno).
func TestPretplataSeUpisujeSvedena(t *testing.T) {
	s := probnaTablica(t)
	// poruka ide korisniku na stranici pretplata, pa je cijela rečenica
	for ime, p := range map[string]struct {
		r      Subscription
		poruka string
	}{
		"vrsta":          {Subscription{Kind: "vodostaji"}, "Pretplata nije dodana: vrsta mora biti"},
		"razina":         {Subscription{Razina: "puno"}, "Pretplata nije dodana: sadržaj uz zapise"},
		"godine obrnuto": {Subscription{YearFrom: 2026, YearTo: 2024, DrziDana: -5}, "Pretplata nije dodana: godina u polju „Do godine” je prije godine u polju „Od godine”."},
	} {
		if _, err := s.AddSubscription(ctxRub, p.r); err == nil || !strings.HasPrefix(err.Error(), p.poruka) {
			t.Errorf("%s: pretplata je upisana ili poruka nije rečenica: %v", ime, err)
		}
	}
	if l, err := s.ListSubscriptions(ctxRub); err != nil || len(l) != 0 {
		t.Fatalf("neispravne pretplate su u bazi: %+v", l)
	}

	r, err := s.AddSubscription(ctxRub, Subscription{Kind: " ocitanja ", SectorID: " p ", DrziDana: -5})
	if err != nil {
		t.Fatal(err)
	}
	k, err := s.AddSubscription(ctxRub, Subscription{Kind: ledger.ChannelVodocuvar, AreaID: 16, YearFrom: 2026, YearTo: 2026, Razina: RazinaKazalo, DrziDana: 14})
	if err != nil {
		t.Fatal(err)
	}
	if r.ID == 0 || k.ID == r.ID {
		t.Errorf("brojevi pravila: %d, %d", r.ID, k.ID)
	}
	l, err := s.ListSubscriptions(ctxRub)
	if err != nil || len(l) != 2 {
		t.Fatalf("pretplate: %+v %v", l, err)
	}
	if g := l[0]; g.Kind != "ocitanja" || g.SectorID != "P" || g.Razina != RazinaSve || g.DrziDana != 0 {
		t.Errorf("svedeno pravilo: %+v", g)
	}
	if g := l[1]; g.Kind != ledger.ChannelVodocuvar || g.AreaID != 16 || g.YearFrom != 2026 || g.YearTo != 2026 || g.Razina != RazinaKazalo || g.DrziDana != 14 {
		t.Errorf("pravilo s razinom kazala: %+v", g)
	}

	// isto pravilo drugi put se ne upisuje, ni kad je drukčije napisano;
	// pravilo koje se razlikuje samo rokom upisuje se
	if _, err := s.AddSubscription(ctxRub, Subscription{Kind: "ocitanja", SectorID: "p"}); !errors.Is(err, ErrIstoPravilo) || !strings.HasPrefix(err.Error(), "Pretplata nije dodana:") {
		t.Errorf("isto pravilo: %v", err)
	}
	if _, err := s.AddSubscription(ctxRub, Subscription{Kind: "ocitanja", SectorID: "P", DrziDana: 30}); err != nil {
		t.Errorf("pravilo s drugim rokom: %v", err)
	}
	if l, err := s.ListSubscriptions(ctxRub); err != nil || len(l) != 3 {
		t.Errorf("pretplate nakon dvostrukog: %+v", l)
	}
	kvarUpisa(t, s.db, "INSERT", "subscriptions")
	if _, err := s.AddSubscription(ctxRub, Subscription{Kind: "prijave"}); err == nil || !strings.Contains(err.Error(), "upis pretplate") {
		t.Errorf("upis koji padne: %v", err)
	}

	// pravilo koje se ne može pročitati (stupac bez vrijednosti): popis javlja grešku
	if _, err := s.db.Exec(`DROP TABLE subscriptions`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddSubscription(ctxRub, Subscription{Kind: "prijave"}); err == nil || !strings.Contains(err.Error(), "upis pretplate") {
		t.Errorf("upis bez tablice: %v", err)
	}
	if _, err := s.db.Exec(`CREATE TABLE subscriptions (id INTEGER PRIMARY KEY, kind TEXT, sector_id TEXT, area_id INTEGER,
		year_from INTEGER, year_to INTEGER, razina TEXT, drzi_dana INTEGER)`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`INSERT INTO subscriptions (kind, sector_id, area_id, year_from, year_to, razina, drzi_dana)
		VALUES ('ocitanja', NULL, 16, 0, 0, 'sve', 0)`); err != nil {
		t.Fatal(err)
	}
	if l, err := s.ListSubscriptions(ctxRub); err == nil {
		t.Errorf("nečitljivo pravilo je pročitano: %+v", l)
	}
}

// Kad se ustroj ne da pročitati, ili se čitanje prekine na pola, ne zna se što
// pravilo za cijeli sektor pokriva: svako pitanje javlja grešku. Pravilo za
// jedno područje ustroj ne treba.
func TestSektorBezUstroja(t *testing.T) {
	s := probnaTablica(t)
	if _, err := s.db.Exec(`INSERT INTO sectors (id, name, vgo_name, center_cop) VALUES ('P', 'Primjer', 'VGO Primjer', 'COP Primjer');
		INSERT INTO areas (id, sector_id, name, vgi_name) VALUES (16, 'P', 'Primjerovo', 'VGI Primjer'), (17, 'P', 'Primjerak', 'VGI Primjer')`); err != nil {
		t.Fatal(err)
	}
	poSektoru := json.RawMessage(`[{"kind":"prijave","sector_id":"P"}]`)
	poPodrucju := json.RawMessage(`[{"kind":"prijave","area_id":16}]`)
	if prati, err := s.Prati(ctxRub, poSektoru); err != nil || !prati("prijave/16/2026") || prati("prijave/3/2026") {
		t.Fatalf("pravilo za cijeli sektor: %v", err)
	}
	greske := func(kad string) {
		t.Helper()
		_, prati := s.Prati(ctxRub, poSektoru)
		_, zeli := s.ZeliSadrzaj(ctxRub, poSektoru)
		_, _, drzi := s.DrziDana(ctxRub, poSektoru)
		if prati == nil || zeli == nil || drzi == nil {
			t.Errorf("%s: Prati %v, ZeliSadrzaj %v, DrziDana %v", kad, prati, zeli, drzi)
		}
		if prati, err := s.Prati(ctxRub, poPodrucju); err != nil || !prati("prijave/16/2026") {
			t.Errorf("%s: pravilo za jedno područje: %v", kad, err)
		}
	}
	// drugi redak pukne pri čitanju
	if _, err := s.db.Exec(`PRAGMA foreign_keys = OFF; ALTER TABLE areas RENAME TO areas_pod;
		CREATE VIEW areas AS SELECT id, CASE WHEN id = 17 THEN json('x') ELSE sector_id END AS sector_id FROM areas_pod`); err != nil {
		t.Fatal(err)
	}
	greske("prekinuto čitanje")
	if _, err := s.db.Exec(`DROP VIEW areas; CREATE VIEW areas AS SELECT NULL AS id, 'P' AS sector_id`); err != nil {
		t.Fatal(err)
	}
	greske("područje bez broja")
	if _, err := s.db.Exec(`DROP VIEW areas`); err != nil {
		t.Fatal(err)
	}
	greske("bez ustroja")
}

// Razmjena pita tablicu što računalo prati: vlastita pravila idu u granicu
// kao JSON popis (bez pravila nil), a tuđa pravila tablica čita istim
// pravilima kao stranica, uz sektor područja iz ustroja. Pravila koja se ne
// daju pročitati su greška, a pravila bez ijednog pravila znače samo
// zajednički kanal. Svaki upis i brisanje javljaju promjenu, i neuspjeli.
func TestTablicaZaRazmjenu(t *testing.T) {
	s := probnaTablica(t)
	promjena := 0
	s.naPromjenu = func() { promjena++ }
	if _, err := s.db.Exec(`INSERT INTO sectors (id, name, vgo_name, center_cop) VALUES ('P', 'Primjer', 'VGO Primjer', 'COP Primjer')`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`INSERT INTO areas (id, sector_id, name, vgi_name) VALUES (16, 'P', 'Primjerovo', 'VGI Primjer')`); err != nil {
		t.Fatal(err)
	}
	if p, err := s.Pravila(ctxRub); err != nil || p != nil {
		t.Errorf("prazna tablica: %s %v", p, err)
	}

	prijave, err := s.AddSubscription(ctxRub, Subscription{Kind: ledger.ChannelPrijave, SectorID: "P", Razina: RazinaPregled, DrziDana: 30})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddSubscription(ctxRub, Subscription{Kind: ledger.ChannelJournals, AreaID: 16, DrziDana: 90}); err != nil {
		t.Fatal(err)
	}
	pravila, err := s.Pravila(ctxRub)
	if err != nil || len(pravila) == 0 {
		t.Fatalf("pravila za granicu: %s %v", pravila, err)
	}

	prati, err := s.Prati(ctxRub, pravila)
	if err != nil || !prati("") || !prati("prijave/16/2026") || prati("ocitanja/16/2026") || prati("prijave/17/2026") {
		t.Errorf("koje kanale pravila pokrivaju: %v", err)
	}
	zeli, err := s.ZeliSadrzaj(ctxRub, pravila)
	if err != nil || !zeli("prijave/16/2026", "image/jpeg") || zeli("prijave/16/2026", "application/pdf") || !zeli("dnevnici/16/2026", "application/pdf") {
		t.Errorf("koji sadržaj računalo dohvaća: %v", err)
	}
	rokZa, najkraci, err := s.DrziDana(ctxRub, pravila)
	if err != nil || najkraci != 30 || rokZa("prijave/16/2026") != 30 || rokZa("dnevnici/16/2026") != 90 || rokZa("") != 0 {
		t.Errorf("rokovi držanja: najkraći %d, %v", najkraci, err)
	}

	// pravila bez ijednog pravila: samo zajednički kanal, bez roka
	if prati, err := s.Prati(ctxRub, nil); err != nil || !prati("") || prati("prijave/16/2026") {
		t.Errorf("bez pravila: %v", err)
	}
	if _, najkraci, err := s.DrziDana(ctxRub, nil); err != nil || najkraci != 0 {
		t.Errorf("rok bez pravila: %d %v", najkraci, err)
	}

	// pravila koja se ne daju pročitati
	losa := json.RawMessage(`"x"`)
	if _, err := s.Prati(ctxRub, losa); err == nil {
		t.Error("Prati je pročitao neispravna pravila")
	}
	if _, err := s.ZeliSadrzaj(ctxRub, losa); err == nil {
		t.Error("ZeliSadrzaj je pročitao neispravna pravila")
	}
	if _, _, err := s.DrziDana(ctxRub, losa); err == nil {
		t.Error("DrziDana je pročitao neispravna pravila")
	}

	if err := s.RemoveSubscription(ctxRub, prijave.ID); err != nil {
		t.Fatal(err)
	}
	if l, err := s.ListSubscriptions(ctxRub); err != nil || len(l) != 1 || l[0].Kind != ledger.ChannelJournals {
		t.Errorf("nakon brisanja: %+v %v", l, err)
	}
	if promjena != 3 {
		t.Errorf("javljeno promjena: %d, a upisa i brisanja je 3", promjena)
	}

	// tablica koja se ne da pročitati: granica ne dobiva pravila
	if _, err := s.db.Exec(`DROP TABLE subscriptions`); err != nil {
		t.Fatal(err)
	}
	if p, err := s.Pravila(ctxRub); err == nil {
		t.Errorf("pravila bez tablice: %s", p)
	}
}
