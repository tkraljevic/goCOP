package main

import (
	"context"
	"database/sql"
	"log"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"gocop/internal/db"
	"gocop/internal/disk"
	"gocop/internal/ledger"
	"gocop/internal/peers"
	"gocop/internal/pretplate"
	"gocop/internal/prognoza"
	"gocop/internal/sadrzaj"
	"gocop/internal/ulogecvora"
	"gocop/internal/web"
)

// cvorPlocice je čvor s glavnom bazom, knjigom, razmjenom i bazom prognoza
func cvorPlocice(t *testing.T) (*sql.DB, *ledger.Recorder, *peers.Service, *sql.DB) {
	t.Helper()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "gocop.db")
	baza, err := db.BazaIzPredloska(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { baza.Close() })
	rec := ledger.New(baza, "pperic-thinkpad")
	cvor, err := peers.LoadNode(dbPath, "pperic-thinkpad", "Probni", "test")
	if err != nil {
		t.Fatal(err)
	}
	mreza, err := peers.NewService(baza, rec, cvor, peers.Ports{})
	if err != nil {
		t.Fatal(err)
	}
	if err := ulogecvora.Prijavi(mreza); err != nil { // kao main.go pri pokretanju
		t.Fatal(err)
	}
	mreza.PostaviProgram("0.0.38-alfa", "")
	postaviPretplate(mreza, baza)
	pb, err := prognoza.Otvori(filepath.Join(dir, "prognoze.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pb.Close() })
	return baza, rec, mreza, pb
}

// stalanMjerac javlja isti disk za svaku mapu
type stalanMjerac disk.Mjera

func (m stalanMjerac) Izmjeri(string) (disk.Mjera, error) { return disk.Mjera(m), nil }

func nadzorMaloMjesta(t *testing.T) *disk.Nadzor {
	t.Helper()
	n := disk.NoviNadzor(stalanMjerac{Disk: "sda", Ukupno: 128e9, Slobodno: 8_290_000_000}, t.Logf,
		mjestaDiska("/data/gocop.db", "/data/vodostaji.db", "", "")...)
	n.Provjeri()
	return n
}

// upozorenjeDiska je disk iz nadzorMaloMjesta na pločici čvora „Probni”
var upozorenjeDiska = web.DiskRazmjene{
	Poruka: "Na disku računala Probni s bazom i arhivom ostalo je 8,2 GB (6 % diska).",
	Savjet: "Oslobodi mjesto ili premjesti arhivu na drugi disk. Ako ne znaš kako, javi administratoru.",
}

// Čvor bez mreže: pločica kaže da nije u mreži i ipak nosi upozorenje o disku
func TestStanjeRazmjeneBezMreze(t *testing.T) {
	_, rec, mreza, _ := cvorPlocice(t)
	st := stanjeRazmjene(context.Background(), mreza, rec, nil, nil, nil, nadzorMaloMjesta(t))
	if st.UMrezi || st.Verzija != "0.0.38-alfa" || len(st.Cvorovi) != 0 {
		t.Errorf("bez mreže: %+v", st)
	}
	if len(st.Disk) != 1 || st.Disk[0] != upozorenjeDiska {
		t.Errorf("disk: %+v", st.Disk)
	}
	if st.Prognoza.Ima || st.Prognoza.Izdaje {
		t.Errorf("prognoza bez izdanja: %+v", st.Prognoza)
	}
}

// Kad čitanje stanja razmjene ne uspije (prekinut kontekst), stanje nosi
// oznaku Neprocitano i upozorenje, pa ga oznaka u gornjoj traci ne pamti.
func TestStanjeRazmjeneKvarOznacavaNeprocitano(t *testing.T) {
	_, rec, mreza, _ := cvorPlocice(t)
	ctx, otkazi := context.WithCancel(context.Background())
	otkazi()
	st := stanjeRazmjene(ctx, mreza, rec, nil, nil, nil, nil)
	if !st.Neprocitano || len(st.Upozorenja) == 0 {
		t.Errorf("prekinut kontekst: Neprocitano=%v Upozorenja=%v", st.Neprocitano, st.Upozorenja)
	}
}

// Čvor u mreži: upareni čvorovi s nazivom ili imenom, dostupnost, zaostatak,
// zapisi koje program ne razumije (ovdje i na drugom računalu), izdavač
// prognoze; bez nadzora diska nema upozorenja o disku
func TestStanjeRazmjeneUMrezi(t *testing.T) {
	ctx := context.Background()
	baza, rec, mreza, pb := cvorPlocice(t)
	if err := mreza.CreateNetwork(ctx, "Proba"); err != nil {
		t.Fatal(err)
	}
	if err := ulogecvora.Postavi(ctx, mreza, ulogecvora.Uloge{Izdaje: true}); err != nil {
		t.Fatal(err)
	}
	sad := time.Now().UTC()
	if _, err := baza.Exec(`INSERT INTO peers (node_id, name, public_key, created_at) VALUES ('laptop-ana', '', 'k1', ?), ('cop-ured', 'COP Ured', 'k2', ?)`, sad, sad); err != nil {
		t.Fatal(err)
	}
	// laptop se zadnji put javio sam kroz tunel, a ovaj ga ne može nazvati
	if _, err := baza.Exec(`INSERT INTO peer_sync (node_id, their_frontier, last_ok, last_error, applied, sent, fails, mogucnosti, ceka_nadogradnju, mogucnosti_poznate,
		put, rtt_ms, put_razlog)
		VALUES ('laptop-ana', '{"treci-cvor":"v-zzz"}', ?, 'dial tcp 192.168.1.30:4710: no route to host', 3, 2, 1, '["razmjena/1"]', 120, 1,
		'tunel', 35, 'nije-se-javio')`, sad); err != nil {
		t.Fatal(err)
	}
	// zapis novije sheme, kakav šalje noviji program
	if _, err := rec.Apply(ctx, []ledger.Version{{VersionID: "0190a000-0000-7000-8000-000000000001", Entity: "proba_novije_sheme", EntityID: "z-1", NodeID: "cop-ured",
		Payload: []byte(`{}`), CreatedAt: sad, SchemaVersion: ledger.SchemaVersion + 1}}); err != nil {
		t.Fatal(err)
	}
	if _, err := pb.Exec(`INSERT INTO izdanja (izdano, verzija, nastalo, cvor) VALUES (?, 1, ?, 'cop-osijek')`, sad.Unix()/3600, sad.Unix()); err != nil {
		t.Fatal(err)
	}
	sp, err := sadrzaj.Otvori("")
	if err != nil {
		t.Fatal(err)
	}
	ra := &razmjenaArhive{rec: rec, arhivaPut: filepath.Join(t.TempDir(), "vodostaji.db"), javljeno: map[string]bool{}}

	st := stanjeRazmjene(ctx, mreza, rec, sp, ra, pb, nil)
	if !st.UMrezi || st.Disk != nil {
		t.Errorf("u mreži: UMrezi %v, disk %+v", st.UMrezi, st.Disk)
	}
	po := map[string]web.CvorRazmjene{}
	for _, c := range st.Cvorovi {
		po[c.Naziv] = c
	}
	ured, laptop := po["COP Ured"], po["laptop-ana"]
	if len(st.Cvorovi) != 2 || len(po) != 2 {
		t.Fatalf("čvorovi: %+v", st.Cvorovi)
	}
	if ured.Naziv != "COP Ured" || ured.Dostupnost != "never" || ured.JosPrima {
		t.Errorf("ured: %+v", ured)
	}
	if laptop.Naziv != "laptop-ana" || laptop.Dostupnost != "online" || !laptop.JosPrima || laptop.Primljeno != 3 || laptop.Poslano != 2 ||
		laptop.Neuspjelih != 1 || !laptop.SamoDolazi || laptop.Zadnja == nil ||
		laptop.Put != "SERVER sync" || laptop.RTTMs != 35 || laptop.RazlogPuta != "nije-se-javio" {
		t.Errorf("laptop: %+v", laptop)
	}
	for _, u := range []string{"Stigao je 1 zapis koji ovaj program još ne razumije. Primijenit će ga nakon nadogradnje goCOP-a.",
		"laptop-ana čuva 120 zapisa koje će primijeniti nakon nadogradnje."} {
		if !slices.Contains(st.Upozorenja, u) {
			t.Errorf("upozorenja bez %q: %q", u, st.Upozorenja)
		}
	}
	if strings.Contains(strings.Join(st.Upozorenja, "\n"), "proba_novije_sheme") {
		t.Errorf("upozorenje nosi ime tablice: %q", st.Upozorenja)
	}
	if p := st.Prognoza; !p.Izdaje || !p.Ima || p.Izdavac != "cop-osijek" || p.Primljeno || p.Nastalo.Unix() != sad.Unix() {
		t.Errorf("prognoza: %+v", p)
	}
	if st.Arhiva.UKazalu != 0 || st.SadrzajCeka != 0 {
		t.Errorf("arhiva %+v, sadržaj čeka %d", st.Arhiva, st.SadrzajCeka)
	}
}

// „Prima se još” piše samo za kanal koji ovaj čvor prati: zajednički uvijek,
// a ostali po pretplatama. Za kanal koji ne prati druga strana mu ne šalje
// ništa, pa ne piše (G4, plan WEB synca, §3); do G4 pisalo je za svaki
// ključ tuđe granice.
func TestStanjeRazmjeneJosPrimaSamoZaPraceno(t *testing.T) {
	ctx := context.Background()
	baza, rec, mreza, _ := cvorPlocice(t)
	if err := mreza.CreateNetwork(ctx, "Proba"); err != nil {
		t.Fatal(err)
	}
	sad := time.Now().UTC()
	if _, err := baza.Exec(`INSERT INTO peers (node_id, name, public_key, created_at) VALUES ('laptop-ana', '', 'k1', ?), ('cop-ured', '', 'k2', ?)`, sad, sad); err != nil {
		t.Fatal(err)
	}
	if _, err := baza.Exec(`INSERT INTO peer_sync (node_id, their_frontier, last_ok, last_error, applied, sent, fails)
		VALUES ('laptop-ana', '{"treci-cvor|ocitanja/3/2026":"v-zzz"}', ?, '', 0, 0, 0), ('cop-ured', '{"treci-cvor":"v-zzz"}', ?, '', 0, 0, 0)`, sad, sad); err != nil {
		t.Fatal(err)
	}
	josPrima := func() map[string]bool {
		out := map[string]bool{}
		for _, c := range stanjeRazmjene(ctx, mreza, rec, nil, nil, nil, nil).Cvorovi {
			out[c.Naziv] = c.JosPrima
		}
		return out
	}
	if j := josPrima(); j["laptop-ana"] || !j["cop-ured"] {
		t.Errorf("bez pretplata: %v", j)
	}
	if _, err := pretplate.NovaTablica(baza, mreza.PretplatePromijenjene).AddSubscription(ctx, pretplate.Subscription{Kind: "ocitanja", AreaID: 3}); err != nil {
		t.Fatal(err)
	}
	if j := josPrima(); !j["laptop-ana"] || !j["cop-ured"] {
		t.Errorf("uz pretplatu na područje 3: %v", j)
	}
}

// Kad se stanje razmjene ne da pročitati, pločica to kaže, a upozorenje o
// disku ostaje
func TestStanjeRazmjeneKojeSeNeCita(t *testing.T) {
	baza, rec, mreza, _ := cvorPlocice(t)
	baza.Close()
	st := stanjeRazmjene(context.Background(), mreza, rec, nil, nil, nil, nadzorMaloMjesta(t))
	if len(st.Upozorenja) != 1 || st.Upozorenja[0] != "Stanje razmjene se ne da pročitati. Osvježi stranicu. Ako se ponovi, razlog je u dnevniku programa." {
		t.Errorf("upozorenja: %q", st.Upozorenja)
	}
	if len(st.Disk) != 1 || st.Disk[0] != upozorenjeDiska {
		t.Errorf("disk: %+v", st.Disk)
	}
}

// Na pločici su samo diskovi s malo mjesta, a čvor bez naziva se zove po
// imenu u mreži
func TestUpozorenjaDiska(t *testing.T) {
	dir := t.TempDir()
	baza, arhiva := filepath.Join(dir, "data"), filepath.Join(dir, "arhiva")
	m := mjeracPoMapi{
		baza:   {Disk: "sda", Ukupno: 128e9, Slobodno: 8_290_000_000},
		arhiva: {Disk: "sdb", Ukupno: 4e12, Slobodno: 2e12},
	}
	n := disk.NoviNadzor(m, t.Logf, mjestaDiska(filepath.Join(baza, "gocop.db"), filepath.Join(arhiva, "vodostaji.db"), "", "")...)
	n.Provjeri()
	u := upozorenjaDiska(n, &peers.Node{ID: "pperic-thinkpad"})
	if len(u) != 1 || u[0].Poruka != "Na disku računala pperic-thinkpad s bazom ostalo je 8,2 GB (6 % diska)." ||
		u[0].Savjet != "Oslobodi mjesto na tom disku. Ako ne znaš kako, javi administratoru." {
		t.Errorf("upozorenja: %+v", u)
	}
	if u := upozorenjaDiska(nil, &peers.Node{ID: "pperic-thinkpad"}); u != nil {
		t.Errorf("bez nadzora: %+v", u)
	}
}

// mjeracPoMapi daje mjeru po mapi
type mjeracPoMapi map[string]disk.Mjera

func (m mjeracPoMapi) Izmjeri(put string) (disk.Mjera, error) { return m[put], nil }

// hvatajDnevnikCvora preusmjerava log.Printf u zaključani spremnik dok test traje.
func hvatajDnevnikCvora(t *testing.T) *zakljucaniDnevnik {
	t.Helper()
	d := &zakljucaniDnevnik{}
	stari := log.Writer()
	log.SetOutput(d)
	t.Cleanup(func() { log.SetOutput(stari) })
	return d
}

// Kad čitanje stanja razmjene ili zapisa odbijenih razmjena padne na bazi,
// pločica Naslovne ne smije pokazati sirov tekst baze; puni razlog ide u
// dnevnik programa.
func TestStanjeRazmjeneBezTekstaBaze(t *testing.T) {
	// 1. Zapis odbijenih razmjena se ne da pročitati (tablica nedostaje)
	dnevnik := hvatajDnevnikCvora(t)
	baza, rec, mreza, _ := cvorPlocice(t)
	if _, err := baza.Exec(`ALTER TABLE razmjena_odbijeno RENAME TO razmjena_odbijeno_nema`); err != nil {
		t.Fatal(err)
	}
	st := stanjeRazmjene(context.Background(), mreza, rec, nil, nil, nil, nil)
	tekst := strings.Join(st.Upozorenja, "\n")
	if !strings.Contains(tekst, "Zapis odbijenih razmjena se ne da pročitati.") ||
		!strings.Contains(tekst, "dnevniku programa") {
		t.Errorf("upozorenja bez poruke za korisnika: %q", st.Upozorenja)
	}
	for _, zabranjeno := range []string{"no such table", "razmjena_odbijeno", "SQL logic error", "sql:"} {
		if strings.Contains(tekst, zabranjeno) {
			t.Errorf("pločica sadrži sirov tekst baze %q: %q", zabranjeno, tekst)
		}
	}
	if d := dnevnik.String(); !strings.Contains(d, "no such table") {
		t.Errorf("dnevnik programa nema puni razlog: %q", d)
	}

	// 2. Stanje razmjene se ne da pročitati (zatvorena baza)
	dnevnik2 := hvatajDnevnikCvora(t)
	baza2, rec2, mreza2, _ := cvorPlocice(t)
	if err := baza2.Close(); err != nil {
		t.Fatal(err)
	}
	st2 := stanjeRazmjene(context.Background(), mreza2, rec2, nil, nil, nil, nadzorMaloMjesta(t))
	if !st2.Neprocitano || len(st2.Upozorenja) != 1 {
		t.Fatalf("zatvorena baza: Neprocitano=%v upozorenja=%q", st2.Neprocitano, st2.Upozorenja)
	}
	if !strings.Contains(st2.Upozorenja[0], "Stanje razmjene se ne da pročitati.") ||
		!strings.Contains(st2.Upozorenja[0], "dnevniku programa") {
		t.Errorf("poruka pločice: %q", st2.Upozorenja[0])
	}
	for _, zabranjeno := range []string{"sql:", "database is closed"} {
		if strings.Contains(st2.Upozorenja[0], zabranjeno) {
			t.Errorf("pločica sadrži sirov tekst baze %q: %q", zabranjeno, st2.Upozorenja[0])
		}
	}
	if d := dnevnik2.String(); !strings.Contains(d, "sql: database is closed") {
		t.Errorf("dnevnik programa nema puni razlog: %q", d)
	}
}
