package main

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/peers"
	"gocop/internal/razmjena"
	"gocop/internal/repository"
)

// primiClanaPlocice stvara drugi čvor, upisuje ga u popis računala mreže i
// izdaje mu važeće članstvo
func primiClanaPlocice(t *testing.T, ctx context.Context, mreza *peers.Service, id, ime string) {
	t.Helper()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "gocop.db")
	b, err := db.BazaIzPredloska(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { b.Close() })
	rec := ledger.New(b, id)
	cvor, err := peers.LoadNode(dbPath, id, ime, "test")
	if err != nil {
		t.Fatal(err)
	}
	drugi, err := peers.NewService(b, rec, cvor, peers.Ports{})
	if err != nil {
		t.Fatal(err)
	}
	zahtjev, kod, err := drugi.NapraviZahtjev()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := mreza.PrimiZahtjev(ctx, zahtjev, kod, false); err != nil {
		t.Fatal(err)
	}
	if err := mreza.SavePeer(ctx, peers.Peer{NodeID: id, Name: ime, PublicKey: cvor.PublicKey()}); err != nil {
		t.Fatal(err)
	}
}

// Upozorenje ograde (Odluke (17. 10. 2026.), 1A): samo uz uključenu ogradu i
// samo za računala bez oznake rupe/1 ili s još nepoznatim mogućnostima,
// imenom kad ga ima
func TestUpozorenjeOgrade(t *testing.T) {
	novo := peers.PeerStatus{Peer: peers.Peer{NodeID: "cop-osijek", Name: "Server"}, Member: true, State: peers.SyncState{Mogucnosti: razmjena.NaseMogucnosti(), MogucnostiPoznate: true}}
	staro := peers.PeerStatus{Peer: peers.Peer{NodeID: "windows-ured", Name: "Kućni Windows"}, Member: true, State: peers.SyncState{Mogucnosti: []string{"razmjena/1"}, MogucnostiPoznate: true}}
	nepoznato := peers.PeerStatus{Peer: peers.Peer{NodeID: "laptop-ana"}, Member: true}
	if got := upozorenjeOgrade(0, []peers.PeerStatus{staro}); got != nil {
		t.Errorf("bez ograde: %q", got)
	}
	if got := upozorenjeOgrade(12, []peers.PeerStatus{novo}); got != nil {
		t.Errorf("svi novi: %q", got)
	}
	clan := peers.PeerStatus{Peer: peers.Peer{NodeID: "laptop-iva"}, Member: true, SamoClanstvo: true}
	if got := upozorenjeOgrade(12, []peers.PeerStatus{novo, clan}); got != nil {
		t.Errorf("član s kojim razgovora nije bilo: %q", got)
	}
	sad := time.Now()
	clan.State.LastOK = &sad
	if got := upozorenjeOgrade(12, []peers.PeerStatus{clan}); len(got) != 1 {
		t.Errorf("član starijeg programa s kojim se razmjenjuje: %q", got)
	}
	jedno := upozorenjeOgrade(1, []peers.PeerStatus{novo, staro})
	if len(jedno) != 1 || jedno[0] != "Ovo računalo ne čuva tuđa očitanja starija od 1 mjeseca, a računalo Kućni Windows ima stariji program koji to ne zna, "+
		"pa bi stara očitanja moglo izgubiti. Dok se Kućni Windows ne nadogradi, isključi ograničenje povijesti (povijest_mjeseci) "+
		"u postavkama ovog računala." {
		t.Errorf("jedno računalo: %q", jedno)
	}
	tri := upozorenjeOgrade(12, []peers.PeerStatus{staro, novo, nepoznato, {Peer: peers.Peer{NodeID: "laptop-ivo"}, Member: true}})
	if len(tri) != 1 || !strings.HasPrefix(tri[0], "Ovo računalo ne čuva tuđa očitanja starija od 12 mjeseci, a računala Kućni Windows, laptop-ana i laptop-ivo imaju stariji program koji to ne zna, pa bi stara očitanja mogla izgubiti.") ||
		!strings.HasSuffix(tri[0], "Dok se ne nadograde, isključi ograničenje povijesti (povijest_mjeseci) u postavkama ovog računala.") {
		t.Errorf("više računala: %q", tri)
	}
}

// Računalo bez važećeg članstva (opozvano, isteklo ili bez potvrde) ne ulazi
// u upozorenje ograde, jer se s njim podaci ionako ne razmjenjuju; računalo
// čije se članstvo nije dalo pročitati ostaje na popisu
func TestUpozorenjeOgradePreskaceNeclanove(t *testing.T) {
	opozvan := peers.PeerStatus{
		Peer:     peers.Peer{NodeID: "teren-marko", Name: "Teren Marko"},
		Clanstvo: peers.Nevazenje{ZastoNevazi: peers.NevaziProvjera},
		State:    peers.SyncState{Mogucnosti: []string{"razmjena/1"}, MogucnostiPoznate: true},
	}
	istekao := peers.PeerStatus{
		Peer:     peers.Peer{NodeID: "teren-petra", Name: "Teren Petra"},
		Clanstvo: peers.Nevazenje{ZastoNevazi: peers.NevaziIsteklo},
		State:    peers.SyncState{Mogucnosti: []string{"razmjena/1"}, MogucnostiPoznate: true},
	}
	bezPotvrde := peers.PeerStatus{
		Peer:     peers.Peer{NodeID: "teren-luka", Name: "Teren Luka"},
		Clanstvo: peers.Nevazenje{ZastoNevazi: peers.NevaziBezPotvrde},
	}
	if got := upozorenjeOgrade(12, []peers.PeerStatus{opozvan, istekao, bezPotvrde}); got != nil {
		t.Errorf("nečlanovi u upozorenju ograde: %q", got)
	}
	nepoznato := peers.PeerStatus{
		Peer:              peers.Peer{NodeID: "teren-maja", Name: "Teren Maja"},
		ClanstvoNepoznato: true,
		State:             peers.SyncState{Mogucnosti: []string{"razmjena/1"}, MogucnostiPoznate: true},
	}
	got := upozorenjeOgrade(12, []peers.PeerStatus{opozvan, nepoznato})
	if len(got) != 1 || !strings.Contains(got[0], "a računalo Teren Maja ima stariji program") {
		t.Errorf("nečitljivo članstvo nije ostalo na popisu: %q", got)
	}
}

// Pločica razmjene iz upozorenja ograde izostavlja opozvano računalo, a kad
// se tablica članstava ne da pročitati, starije računalo ostaje na popisu
func TestStanjeRazmjeneOgradaClanstvo(t *testing.T) {
	ctx := context.Background()
	baza, rec, mreza, _ := cvorPlocice(t)
	if err := mreza.CreateNetwork(ctx, "Proba"); err != nil {
		t.Fatal(err)
	}
	mreza.SetWantsAll(true)
	repository.SetReadingHistoryPolicy(repository.ReadingHistoryPolicy{Months: 12})
	t.Cleanup(func() { repository.SetReadingHistoryPolicy(repository.ReadingHistoryPolicy{}) })
	primiClanaPlocice(t, ctx, mreza, "teren-zoran", "Teren Zoran")

	st := stanjeRazmjene(ctx, mreza, rec, nil, nil, nil, nil)
	if !slices.ContainsFunc(st.Upozorenja, func(u string) bool { return strings.Contains(u, "a računalo Teren Zoran ima stariji program") }) {
		t.Fatalf("član nije u upozorenju ograde: %q", st.Upozorenja)
	}
	if _, err := mreza.RevokeMembership(ctx, "teren-zoran"); err != nil {
		t.Fatal(err)
	}
	st = stanjeRazmjene(ctx, mreza, rec, nil, nil, nil, nil)
	if slices.ContainsFunc(st.Upozorenja, func(u string) bool { return strings.Contains(u, "Teren Zoran ima stariji program") }) {
		t.Errorf("opozvani član ostao u upozorenju ograde: %q", st.Upozorenja)
	}
	if _, err := baza.Exec(`DROP TABLE memberships`); err != nil {
		t.Fatal(err)
	}
	st = stanjeRazmjene(ctx, mreza, rec, nil, nil, nil, nil)
	if !slices.ContainsFunc(st.Upozorenja, func(u string) bool { return strings.Contains(u, "a računalo Teren Zoran ima stariji program") }) {
		t.Errorf("uz nečitljiva članstva računalo nije ostalo na popisu: %q", st.Upozorenja)
	}
}

// Pločica nosi upozorenje ograde i ono što se predugo traži
func TestStanjeRazmjeneRupe(t *testing.T) {
	ctx := context.Background()
	baza, rec, mreza, _ := cvorPlocice(t)
	if err := mreza.CreateNetwork(ctx, "Proba"); err != nil {
		t.Fatal(err)
	}
	mreza.SetWantsAll(true)
	repository.SetReadingHistoryPolicy(repository.ReadingHistoryPolicy{Months: 12})
	t.Cleanup(func() { repository.SetReadingHistoryPolicy(repository.ReadingHistoryPolicy{}) })
	sad := time.Now().UTC()
	primiClanaPlocice(t, ctx, mreza, "laptop-ana", "")
	if _, err := baza.Exec(`INSERT INTO rupe_knjige (node_id, channel, trazi_od, trazi_do, trazi_nastalo) VALUES ('laptop-ana', 'ocitanja/16/2024', '', 'v-1', ?)`,
		sad.Add(-48*time.Hour).Truncate(time.Second)); err != nil {
		t.Fatal(err)
	}
	st := stanjeRazmjene(ctx, mreza, rec, nil, nil, nil, nil)
	var ograda, nedostaje bool
	for _, u := range st.Upozorenja {
		ograda = ograda || strings.Contains(u, "a računalo laptop-ana ima stariji program")
		nedostaje = nedostaje || strings.HasPrefix(u, "Od računala laptop-ana možda nedostaju neki zapisi ili još čekaju provjeru potpisa.")
	}
	if !ograda || !nedostaje {
		t.Errorf("upozorenja: %q", st.Upozorenja)
	}
}

// Pločica nosi kvarove razmjene iza onoga što se predugo traži, istim
// rečenicama i redom kao prije seljenja rečenica iz razmjene (N05-PR29), a
// kad se zapis odbijenog ne da pročitati, kaže to
func TestStanjeRazmjeneKvarovi(t *testing.T) {
	ctx := context.Background()
	baza, rec, mreza, _ := cvorPlocice(t)
	if err := mreza.CreateNetwork(ctx, "Proba"); err != nil {
		t.Fatal(err)
	}
	mreza.SetWantsAll(true)
	sad := time.Now().UTC().Truncate(time.Second)
	if _, err := baza.Exec(`INSERT INTO peers (node_id, name, public_key, created_at) VALUES ('laptop-ana', 'Laptop Ana', 'k1', ?)`, sad); err != nil {
		t.Fatal(err)
	}
	if _, err := baza.Exec(`INSERT INTO rupe_knjige (node_id, channel, trazi_od, trazi_do, trazi_nastalo) VALUES ('laptop-ana', 'ocitanja/16/2024', '', 'v-1', ?)`,
		sad.Add(-48*time.Hour)); err != nil {
		t.Fatal(err)
	}
	for _, r := range [][3]string{{"vrata", "nije-clan", "laptop-ana"}, {"verzija", peers.RazlogKrivPotpis, "laptop-ana"}, {"verzija", peers.RazlogKrivPotpis, ""}} {
		if _, err := baza.Exec(`INSERT INTO razmjena_odbijeno (dan, vrsta, put, razlog, racunalo, broj, zadnje) VALUES (?, ?, 'port', ?, ?, 1, ?)`,
			sad.Format(time.DateOnly), r[0], r[1], r[2], sad); err != nil {
			t.Fatal(err)
		}
	}
	// isti broj i dan: zapis odbijenog ide po imenu računala, uvoz (bez
	// računala) prvi
	ocekivano := []string{
		"Od računala Laptop Ana možda nedostaju neki zapisi ili još čekaju provjeru potpisa. Program ih sam traži od ostalih računala.",
		"Laptop Ana zove ovo računalo, ali ovdje nije član mreže (članstvo je isteklo ili je opozvano), pa razmjena s njim ne ide. Javi administratoru.",
		"U uvezenoj datoteci bilo je promjena s potpisom autora koji ne vrijedi, pa nisu upisane. Javi administratoru.",
		"Od računala Laptop Ana stiglo je promjena s potpisom autora koji ne vrijedi, pa nisu upisane. Javi administratoru.",
	}
	st := stanjeRazmjene(ctx, mreza, rec, nil, nil, nil, nil)
	i := slices.Index(st.Upozorenja, ocekivano[0])
	if i < 0 || len(st.Upozorenja) < i+len(ocekivano) || !slices.Equal(st.Upozorenja[i:i+len(ocekivano)], ocekivano) {
		t.Errorf("upozorenja:\n%s", strings.Join(st.Upozorenja, "\n"))
	}
	if _, err := baza.Exec(`DROP TABLE razmjena_odbijeno`); err != nil {
		t.Fatal(err)
	}
	st = stanjeRazmjene(ctx, mreza, rec, nil, nil, nil, nil)
	if !slices.Contains(st.Upozorenja, "Zapis odbijenih razmjena se ne da pročitati. Osvježi stranicu. Ako se ponovi, razlog je u dnevniku programa.") ||
		strings.Contains(strings.Join(st.Upozorenja, "\n"), "no such table") {
		t.Errorf("bez tablice odbijenog:\n%s", strings.Join(st.Upozorenja, "\n"))
	}
}
